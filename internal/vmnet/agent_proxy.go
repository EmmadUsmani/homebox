//go:build darwin || linux

package vmnet

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"time"

	"github.com/EmmadUsmani/homebox/internal/agentproxy"
	"golang.org/x/time/rate"
)

func startAgents(config Config, executable string, command *exec.Cmd, launch *AgentLaunch) (func(), error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	command.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	command.ExtraFiles = append(command.ExtraFiles, reader)
	var broker *os.File
	if launch.Codex {
		var err error
		broker, err = startCodexBroker(config, executable, launch, command.Stderr)
		if err != nil {
			reader.Close()
			writer.Close()
			return nil, err
		}
		command.ExtraFiles = append(command.ExtraFiles, broker)
	}
	go func() {
		defer writer.Close()
		_ = json.NewEncoder(writer).Encode(launch)
	}()
	return func() {
		reader.Close()
		if broker != nil {
			broker.Close()
		}
	}, nil
}

func loadAgents(ctx context.Context, config Config, logger *slog.Logger, listeners map[netip.Addr]*proxyListener) error {
	fd := uintptr(3)
	if config.GitHub {
		fd += 2
	}
	secret := os.NewFile(fd, "agent proxy launch data")
	defer secret.Close()
	var launch AgentLaunch
	if err := json.NewDecoder(io.LimitReader(secret, 2<<20)).Decode(&launch); err != nil {
		return errors.New("invalid agent proxy launch data")
	}
	cert, err := tls.X509KeyPair(launch.Cert, launch.Key)
	if err != nil {
		return errors.New("invalid agent proxy TLS certificate")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(launch.Roots) {
		return errors.New("invalid agent proxy upstream trust store")
	}
	endpoints := make(map[string]agentEndpoint, 2)
	if launch.ClaudeToken != "" {
		transport := agentTransport(hostEgress(), roots, agentproxy.ClaudeUpstream)
		endpoints[agentproxy.ClaudeHost] = agentEndpoint{ClaudeProxyIP, agentproxy.ClaudeToken(launch.ClaudeToken), transport}
	}
	if launch.Codex {
		transport := agentTransport(hostEgress(), roots, agentproxy.CodexUpstream)
		client, err := openCodexBroker(fd + 1)
		if err != nil {
			return err
		}
		context.AfterFunc(ctx, func() { client.conn.Close() })
		endpoints[agentproxy.CodexHost] = agentEndpoint{CodexProxyIP, client, transport}
	}
	if len(endpoints) == 0 {
		return errors.New("missing agent proxy credentials")
	}
	for _, endpoint := range endpoints {
		if _, err := endpoint.credentials.Identity(); err != nil {
			return err
		}
	}
	for host, endpoint := range endpoints {
		listeners[netip.MustParseAddr(endpoint.ip)] = serveAgent(ctx, logger, host, cert, endpoint)
	}
	return nil
}

type agentEndpoint struct {
	ip          string
	credentials agentproxy.Credentials
	transport   *http.Transport
}

func serveAgent(ctx context.Context, logger *slog.Logger, host string, cert tls.Certificate, endpoint agentEndpoint) *proxyListener {
	listenCtx, stop := context.WithCancel(ctx)
	listener := &proxyListener{ctx: listenCtx, stop: stop, connections: make(chan net.Conn)}
	proxy := agentproxy.Proxy{
		Host: host, Transport: endpoint.transport, Credentials: endpoint.credentials,
		Log: logger, Audit: rate.NewLimiter(10, 20),
	}
	slots := make(chan struct{}, 4)
	server := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       20 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// TLS and HTTP parser errors can contain guest-controlled bytes.
		ErrorLog: slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError),
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				proxy.ServeHTTP(w, r)
			default:
				http.Error(w, "agent proxy busy", http.StatusServiceUnavailable)
			}
		}),
	}
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if hello.ServerName != host {
				return nil, errors.New("unexpected agent proxy TLS name")
			}
			return &cert, nil
		},
	}
	context.AfterFunc(ctx, func() {
		server.Close()
		endpoint.transport.CloseIdleConnections()
	})
	go server.Serve(tls.NewListener(listener, tlsConfig))
	return listener
}

func agentTransport(egress gatewayEgress, roots *x509.CertPool, host string) *http.Transport {
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		for _, address := range []string{"9.9.9.9", "1.1.1.1"} {
			ip := netip.MustParseAddr(address)
			if egress.denialReason(ip) == "" {
				if conn, err := egress.dial(ctx, network+"4", netip.AddrPortFrom(ip, 53).String()); err == nil {
					return conn, nil
				}
			}
		}
		return nil, errors.New("agent proxy DNS unavailable")
	}}
	return &http.Transport{
		TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, ServerName: host},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 45 * time.Second,
		IdleConnTimeout:       time.Minute,
		MaxIdleConns:          4,
		DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
			if target != net.JoinHostPort(host, "443") {
				return nil, errors.New("unexpected agent proxy upstream")
			}
			addresses, err := resolver.LookupNetIP(ctx, "ip4", host)
			if err == nil {
				for _, address := range addresses {
					if egress.denialReason(address) == "" {
						if conn, err := egress.dial(ctx, "tcp4", netip.AddrPortFrom(address, 443).String()); err == nil {
							return conn, nil
						}
					}
				}
			}
			return nil, errors.New("agent proxy upstream unavailable")
		},
	}
}
