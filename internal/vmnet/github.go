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

func loadGitHub(ctx context.Context, logger *slog.Logger, egress gatewayEgress) (map[netip.Addr]*proxyListener, error) {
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
	listeners := make(map[netip.Addr]*proxyListener, 2)
	for address, host := range map[string]string{GitHubGitIP: githubproxy.GitHost, GitHubAPIIP: githubproxy.APIHost} {
		listenCtx, stop := context.WithCancel(ctx)
		listener := &proxyListener{ctx: listenCtx, stop: stop, connections: make(chan net.Conn)}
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
				return dialProxyUpstream(ctx, egress, host)
			default:
				return nil, errors.New("unexpected GitHub upstream")
			}
		},
	}
}
