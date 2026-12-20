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
	"time"

	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"golang.org/x/time/rate"
)

type GitHubLaunch struct {
	Cert, Key, Roots []byte
	Token            string
	AllowWorkflows   bool
}

func loadGitHub(ctx context.Context, logger *slog.Logger, egress gatewayEgress) (map[netip.Addr]*gitHubListener, error) {
	secret := os.NewFile(3, "GitHub launch data")
	defer secret.Close()
	var launch GitHubLaunch
	decoder := json.NewDecoder(io.LimitReader(secret, 2<<20))
	if err := decoder.Decode(&launch); err != nil || launch.Token == "" {
		return nil, errors.New("invalid GitHub proxy launch data")
	}
	workerFile := os.NewFile(4, "Git verification channel")
	worker, err := net.FileConn(workerFile)
	workerFile.Close()
	if err != nil {
		return nil, errors.New("GitHub verifier channel unavailable")
	}
	worker.SetReadDeadline(time.Now().Add(3 * time.Second))
	var ready [1]byte
	if _, err := io.ReadFull(worker, ready[:]); err != nil || ready[0] != 1 {
		worker.Close()
		return nil, errors.New("GitHub verifier failed confinement or startup")
	}
	worker.SetReadDeadline(time.Time{})
	cert, err := tls.X509KeyPair(launch.Cert, launch.Key)
	if err != nil {
		worker.Close()
		return nil, errors.New("invalid GitHub proxy TLS certificate")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(launch.Roots) {
		worker.Close()
		return nil, errors.New("invalid GitHub upstream trust store")
	}
	transport := githubTransport(egress, roots)
	context.AfterFunc(ctx, func() {
		worker.Close()
		transport.CloseIdleConnections()
	})
	policy := githubproxy.Policy{AllowWorkflows: launch.AllowWorkflows}
	proxy := githubproxy.Proxy{
		Policy: policy, Token: launch.Token, Transport: transport, Log: logger, AuditRate: rate.NewLimiter(20, 80),
		Verifier: &githubproxy.PackVerifier{Transport: transport, Token: launch.Token, Worker: worker},
	}
	slots := make(chan struct{}, 4)
	listeners := make(map[netip.Addr]*gitHubListener, 2)
	for address, host := range map[string]string{GitHubGitIP: githubproxy.GitHost, GitHubAPIIP: githubproxy.APIHost} {
		listenCtx, stop := context.WithCancel(ctx)
		listener := &gitHubListener{ctx: listenCtx, stop: stop, connections: make(chan net.Conn)}
		handler := proxy.Handler(host)
		server := &http.Server{
			BaseContext:       func(net.Listener) context.Context { return ctx },
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       2 * time.Minute,
			WriteTimeout:      2 * time.Minute,
			IdleTimeout:       20 * time.Second,
			MaxHeaderBytes:    16 << 10,
			ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
					handler.ServeHTTP(w, r)
				default:
					http.Error(w, "GitHub proxy busy", http.StatusServiceUnavailable)
				}
			}),
		}
		tlsConfig := &tls.Config{
			MinVersion: tls.VersionTLS12,
			GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if hello.ServerName != host {
					return nil, errors.New("unexpected GitHub TLS name")
				}
				return &cert, nil
			},
		}
		context.AfterFunc(ctx, func() { server.Close() })
		go server.Serve(tls.NewListener(listener, tlsConfig))
		listeners[netip.MustParseAddr(address)] = listener
	}
	return listeners, nil
}

func githubTransport(egress gatewayEgress, roots *x509.CertPool) *http.Transport {
	return &http.Transport{
		TLSClientConfig:       &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       time.Minute,
		MaxIdleConns:          4,
		DialContext: func(ctx context.Context, _, target string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(target)
			if err != nil || port != "443" {
				return nil, errors.New("unexpected GitHub upstream")
			}
			switch host {
			case githubproxy.GitHost, githubproxy.APIHost, githubproxy.ArchiveHost, githubproxy.ReleaseAssetHost:
				return dialGitHub(ctx, egress, host)
			default:
				return nil, errors.New("unexpected GitHub upstream")
			}
		},
	}
}

func dialGitHub(ctx context.Context, egress gatewayEgress, host string) (net.Conn, error) {
	for _, server := range []string{"9.9.9.9", "1.1.1.1"} {
		conn, err := dialGitHubVia(ctx, egress, host, netip.MustParseAddr(server))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("GitHub upstream address unavailable")
}

func dialGitHubVia(ctx context.Context, egress gatewayEgress, host string, server netip.Addr) (net.Conn, error) {
	if egress.denialReason(server) != "" {
		return nil, errors.New("GitHub DNS destination refused")
	}
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return egress.dial(ctx, network+"4", netip.AddrPortFrom(server, 53).String())
	}}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	addresses, err := resolver.LookupNetIP(lookup, "ip4", host+".")
	cancel()
	if err != nil {
		return nil, err
	}
	attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, address := range addresses {
		if egress.denialReason(address) == "" {
			conn, err := egress.dial(attempt, "tcp4", netip.AddrPortFrom(address, 443).String())
			if err == nil {
				return conn, nil
			}
		}
	}
	return nil, errors.New("GitHub upstream address unavailable")
}

type gitHubListener struct {
	ctx         context.Context
	stop        context.CancelFunc
	connections chan net.Conn
}

func (l *gitHubListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

func (l *gitHubListener) Close() error   { l.stop(); return nil }
func (l *gitHubListener) Addr() net.Addr { return &net.TCPAddr{Port: 443} }

type routedGitHubConn struct {
	net.Conn
	done chan struct{}
}

func (c *routedGitHubConn) Close() error {
	defer func() {
		select {
		case c.done <- struct{}{}:
		default:
		}
	}()
	return c.Conn.Close()
}

func (l *gitHubListener) route(ctx context.Context, conn net.Conn) {
	c := &routedGitHubConn{Conn: conn, done: make(chan struct{}, 1)}
	defer c.Close()
	select {
	case l.connections <- c:
	case <-l.ctx.Done():
		return
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Second):
		return
	}
	select {
	case <-c.done:
	case <-ctx.Done():
	}
}
