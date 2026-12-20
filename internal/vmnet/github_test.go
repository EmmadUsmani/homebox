//go:build darwin || linux

package vmnet

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"

	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"golang.org/x/net/dns/dnsmessage"
)

func TestProxyDNSFallbackChecksEveryAddress(t *testing.T) {
	for _, tt := range []struct {
		name   string
		agent  bool
		second [4]byte
		ok     bool
	}{
		{"GitHub public fallback", false, [4]byte{192, 0, 0, 9}, true},
		{"agent public fallback", true, [4]byte{192, 0, 0, 9}, true},
		{"GitHub denied by both", false, [4]byte{127, 0, 0, 1}, false},
		{"agent denied by both", true, [4]byte{127, 0, 0, 1}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dialedSecond := false
			egress := gatewayEgress{
				denialReason: func(addr netip.Addr) string {
					if addr.IsLoopback() {
						return "loopback"
					}
					return ""
				},
				dial: func(_ context.Context, network, target string) (net.Conn, error) {
					switch target {
					case "9.9.9.9:53":
						return gitHubDNSReply(t, [4]byte{127, 0, 0, 1}), nil
					case "1.1.1.1:53":
						dialedSecond = true
						return gitHubDNSReply(t, tt.second), nil
					case "192.0.0.9:443":
						conn, peer := net.Pipe()
						peer.Close()
						return conn, nil
					default:
						t.Errorf("unexpected egress dial %s %s", network, target)
						return nil, errors.New("unexpected egress")
					}
				},
			}
			transport, host := githubTransport(egress, nil), githubproxy.GitHost
			if tt.agent {
				host = "fixture.invalid"
				transport = agentTransport(egress, nil, host)
			}
			conn, err := transport.DialContext(t.Context(), "tcp", host+":443")
			if conn != nil {
				conn.Close()
			}
			if (err == nil) != tt.ok || !dialedSecond {
				t.Fatalf("error = %v, used second provider = %t", err, dialedSecond)
			}
		})
	}
}

func gitHubDNSReply(t *testing.T, addr [4]byte) net.Conn {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		var length [2]byte
		if _, err := io.ReadFull(server, length[:]); err != nil {
			return
		}
		query := make([]byte, binary.BigEndian.Uint16(length[:]))
		var response dnsmessage.Message
		if _, err := io.ReadFull(server, query); err != nil || response.Unpack(query) != nil || len(response.Questions) != 1 {
			t.Error("invalid DNS query")
			return
		}
		response.Response = true
		response.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: response.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
			Body:   &dnsmessage.AResource{A: addr},
		}}
		wire, err := response.AppendPack(length[:])
		if err != nil {
			t.Error(err)
			return
		}
		binary.BigEndian.PutUint16(wire[:2], uint16(len(wire)-2))
		server.Write(wire)
	}()
	return client
}
