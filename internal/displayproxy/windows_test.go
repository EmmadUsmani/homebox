package displayproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/net/websocket"
)

func TestWindowsViewerRequiresBootstrapAndRelaysBinaryRFB(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	received := make(chan string, 1)
	proxy, err := startWindowsViewer(ctx, "dGVzdGlu", func(context.Context) (net.Conn, error) {
		host, guest := net.Pipe()
		go func() {
			defer guest.Close()
			_, _ = guest.Write([]byte("RFB 003.008\n"))
			input, _ := io.ReadAll(guest)
			received <- string(input)
		}()
		return host, nil
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if err := proxy.Wait(); err != nil {
			t.Error(err)
		}
	})

	bootstrap := request(t, proxy.BootstrapURL)
	origin := bootstrap.URL.Scheme + "://" + bootstrap.URL.Host
	base := strings.TrimSuffix(bootstrap.URL.Path, "bootstrap")
	target := origin + base + "credentials"
	client := noRedirectClient(t)
	send(t, client, request(t, target), http.StatusUnauthorized)
	send(t, client, bootstrap, http.StatusSeeOther)
	send(t, client, bootstrap, http.StatusUnauthorized)
	send(t, client, request(t, target), http.StatusForbidden)

	authorized := request(t, target)
	authorized.Header.Set("Sec-Fetch-Site", "same-origin")
	response, err := client.Do(authorized)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" ||
		string(data) != "{\"password\":\"dGVzdGlu\"}\n" {
		t.Fatalf("unexpected credential response (%d): %s, %v", response.StatusCode, data, err)
	}

	config, err := websocket.NewConfig("ws://"+bootstrap.URL.Host+base+"websockify", origin)
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := websocket.DialConfig(config); err == nil {
		conn.Close()
		t.Fatal("upgraded a WebSocket without a desktop cookie")
	}
	for _, cookie := range client.Jar.Cookies(authorized.URL) {
		config.Header.Add("Cookie", cookie.String())
	}
	conn, err := websocket.DialConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	var banner []byte
	if err := binaryMessage.Receive(conn, &banner); err != nil || string(banner) != "RFB 003.008\n" {
		t.Fatalf("RFB banner = %q, err = %v", banner, err)
	}
	if err := websocket.Message.Send(conn, []byte("input")); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if input := <-received; input != "input" {
		t.Fatalf("RFB input = %q", input)
	}
}
