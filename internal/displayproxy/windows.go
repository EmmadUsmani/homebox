package displayproxy

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/EmmadUsmani/homebox/internal/sshx"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/websocket"
)

// WindowsGuestPort is reserved for the guest-loopback RFB service.
const WindowsGuestPort = 5900

const windowsEndpoint = "127.0.0.1:5900"

//go:embed novnc/viewer.html novnc/viewer.js novnc/novnc.js
var windowsViewer embed.FS

// OpenWindows serves noVNC and tunnels RFB to guest loopback over pinned SSH.
func OpenWindows(ctx context.Context, client *ssh.Client) (*Proxy, error) {
	read, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output vncCredential
	err := runSSHCommand(read, client, sshx.PowerShellCommand(`
$ErrorActionPreference = 'Stop'
$path = Join-Path $env:ProgramData 'HomeboxDesktop/credential'
if (!(Test-Path -LiteralPath $path)) { exit 42 }
Add-Type -AssemblyName System.Security
$bytes = [Security.Cryptography.ProtectedData]::Unprotect(
    [IO.File]::ReadAllBytes($path), $null, 'LocalMachine')
[Console]::Write([Text.Encoding]::ASCII.GetString($bytes))
`), nil, &output, nil)
	var exit *ssh.ExitError
	if errors.As(err, &exit) && exit.ExitStatus() == 42 {
		return nil, ErrLayerMissing
	}
	if err != nil {
		return nil, fmt.Errorf("read Windows desktop credential over pinned SSH: %w", err)
	}
	password := string(output)
	decoded, err := base64.StdEncoding.DecodeString(password)
	if err != nil || len(decoded) != 6 || len(password) != 8 {
		return nil, errors.New("Windows desktop returned an invalid credential")
	}
	return startWindowsViewer(ctx, password, func(ctx context.Context) (net.Conn, error) {
		return client.DialContext(ctx, "tcp", windowsEndpoint)
	})
}

func startWindowsViewer(ctx context.Context, password string, dial func(context.Context) (net.Conn, error)) (*Proxy, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", serveWindowsAsset("viewer.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /viewer.js", serveWindowsAsset("viewer.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /novnc.js", serveWindowsAsset("novnc.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /credentials", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "desktop viewer required", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"password": password})
	})
	mux.Handle("GET /websockify", websocket.Handler(func(ws *websocket.Conn) {
		bridgeRFB(ws, dial)
	}))
	return serveBrowser(ctx, mux, func() {}, bootstrapTTL, true, true)
}

func serveWindowsAsset(name, contentType string) http.HandlerFunc {
	content, err := windowsViewer.ReadFile("novnc/" + name)
	if err != nil {
		panic(err) // The named assets are embedded at build time.
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(content)
	}
}

func bridgeRFB(ws *websocket.Conn, dial func(context.Context) (net.Conn, error)) {
	ctx, cancel := context.WithTimeout(ws.Request().Context(), 5*time.Second)
	guest, err := dial(ctx)
	cancel()
	if err != nil {
		return
	}
	defer guest.Close()
	defer ws.Close()
	ws.PayloadType = websocket.BinaryFrame
	ws.MaxPayloadBytes = 64 << 10
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_, _ = io.Copy(ws, guest)
		_ = ws.Close()
	}()
	for {
		var data []byte
		if err := binaryMessage.Receive(ws, &data); err != nil {
			break
		}
		if _, err := guest.Write(data); err != nil {
			break
		}
	}
	_ = guest.Close()
	_ = ws.SetWriteDeadline(time.Now())
	<-stopped
}

var binaryMessage = websocket.Codec{
	Unmarshal: func(data []byte, frame byte, value any) error {
		if frame != websocket.BinaryFrame {
			return errors.New("RFB requires binary WebSocket frames")
		}
		*value.(*[]byte) = data
		return nil
	},
}

// The guest is untrusted and a VNC credential is exactly eight bytes.
type vncCredential []byte

func (c *vncCredential) Write(p []byte) (int, error) {
	if len(*c)+len(p) > 8 {
		return 0, errors.New("Windows desktop credential exceeds eight bytes")
	}
	*c = append(*c, p...)
	return len(p), nil
}
