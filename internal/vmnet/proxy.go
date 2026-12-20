//go:build darwin || linux

package vmnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

// The transport must check the upstream authority before resolving it.
func dialProxyUpstream(ctx context.Context, egress gatewayEgress, host string) (net.Conn, error) {
	for _, server := range []string{"9.9.9.9", "1.1.1.1"} {
		conn, err := dialProxyUpstreamVia(ctx, egress, host, netip.MustParseAddr(server))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("proxy upstream address unavailable")
}

func dialProxyUpstreamVia(ctx context.Context, egress gatewayEgress, host string, server netip.Addr) (net.Conn, error) {
	if egress.denialReason(server) != "" {
		return nil, errors.New("proxy DNS destination refused")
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
	return nil, errors.New("proxy upstream address unavailable")
}

type proxyListener struct {
	ctx         context.Context
	stop        context.CancelFunc
	connections chan net.Conn
}

func (l *proxyListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

func (l *proxyListener) Close() error   { l.stop(); return nil }
func (l *proxyListener) Addr() net.Addr { return &net.TCPAddr{Port: 443} }

type routedProxyConn struct {
	net.Conn
	done chan struct{}
}

func (c *routedProxyConn) Close() error {
	defer func() {
		select {
		case c.done <- struct{}{}:
		default:
		}
	}()
	return c.Conn.Close()
}

func (l *proxyListener) route(ctx context.Context, conn net.Conn) {
	c := &routedProxyConn{Conn: conn, done: make(chan struct{}, 1)}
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
