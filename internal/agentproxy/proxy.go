package agentproxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/time/rate"
)

const (
	ClaudeHost     = "claude.homebox.invalid"
	CodexHost      = "codex.homebox.invalid"
	ClaudeUpstream = "api.anthropic.com"
	CodexUpstream  = "chatgpt.com"
	CodexAuthHost  = "auth.openai.com"
	Placeholder    = "homebox-agent-placeholder"
	maxRequest     = 16 << 20
)

type Identity struct {
	Access  string
	Account string
}

// Credentials obtains a host identity. A rejected Codex access token may be
// refreshed with Refresh. Claude setup tokens are replaced by the owner.
type Credentials interface {
	Identity() (Identity, error)
	Refresh(context.Context, Identity) (Identity, error)
}

type ClaudeToken string

func (token ClaudeToken) Identity() (Identity, error) {
	access := string(token)
	if !strings.HasPrefix(access, "sk-ant-oat01-") || !validCredential(access) {
		return Identity{}, errors.New("invalid Claude setup token")
	}
	return Identity{Access: access}, nil
}

func (ClaudeToken) Refresh(context.Context, Identity) (Identity, error) {
	return Identity{}, errors.New("Claude setup token needs owner rotation")
}

func validCredential(value string) bool {
	return value != "" && strings.IndexFunc(value, func(r rune) bool {
		return r <= ' ' || r >= 127
	}) == -1
}

type Proxy struct {
	Host        string
	Credentials Credentials
	Transport   http.RoundTripper
	Log         *slog.Logger
	Audit       *rate.Limiter
}

type route struct {
	method, path string
}

var allowed = map[string]map[route]bool{
	ClaudeHost: {
		{http.MethodPost, "/v1/messages"}:              true,
		{http.MethodPost, "/v1/messages/count_tokens"}: true,
	},
	CodexHost: {
		{http.MethodGet, "/backend-api/codex/models"}:     true,
		{http.MethodPost, "/backend-api/codex/responses"}: true,
	},
}

func (p Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, upstream := p.forward(w, r)
	if p.Log != nil && p.Audit.Allow() {
		p.Log.Info("agent proxy request", "provider", p.Host, "status", status, "upstream_status", upstream)
	}
}

func (p Proxy) forward(w http.ResponseWriter, r *http.Request) (int, int) {
	upstreamStatus := 0
	refuse := func(status int, message string) (int, int) {
		http.Error(w, message, status)
		return status, upstreamStatus
	}
	if r.Host != p.Host || r.TLS == nil || r.TLS.ServerName != p.Host ||
		r.URL.IsAbs() || r.URL.RawPath != "" || r.URL.ForceQuery ||
		!allowed[p.Host][route{r.Method, r.URL.Path}] || !p.validQuery(r.URL) ||
		len(r.Header.Values("Authorization")) != 1 ||
		r.Header.Get("Authorization") != "Bearer "+Placeholder || len(r.Header.Values("X-Api-Key")) != 0 ||
		r.Header.Get("Content-Encoding") != "" || r.Header.Get("Upgrade") != "" {
		return refuse(http.StatusForbidden, "agent proxy request refused")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		return refuse(http.StatusBadRequest, "agent proxy request body unreadable")
	}
	if (r.Method == http.MethodGet && len(body) != 0) ||
		(r.Method == http.MethodPost && (r.Header.Get("Content-Type") != "application/json" || !json.Valid(body))) {
		return refuse(http.StatusBadRequest, "agent proxy expects a JSON model request")
	}

	identity, err := p.Credentials.Identity()
	if err != nil {
		return refuse(http.StatusServiceUnavailable, "agent proxy credential unavailable")
	}
	request := func(identity Identity) (*http.Response, error) {
		return p.Transport.RoundTrip(p.upstream(r, body, identity))
	}
	response, err := request(identity)
	if err == nil {
		upstreamStatus = response.StatusCode
	}
	if err == nil && response.StatusCode == http.StatusUnauthorized && p.Host == CodexHost {
		response.Body.Close()
		identity, err = p.Credentials.Refresh(r.Context(), identity)
		if err == nil {
			response, err = request(identity)
		}
	}
	if err != nil {
		return refuse(http.StatusBadGateway, "agent proxy upstream unavailable")
	}
	defer response.Body.Close()
	upstreamStatus = response.StatusCode
	if response.StatusCode >= 300 {
		status := response.StatusCode
		if status < 400 || status == http.StatusUnauthorized {
			status = http.StatusBadGateway
		}
		return refuse(status, "agent proxy upstream rejected the request")
	}
	content, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	reader := bufio.NewReader(response.Body)
	if content != "application/json" && content != "text/event-stream" {
		// Some Responses frontends omit the SSE content type. Accept only
		// a recognizable event stream and supply its canonical media type.
		prefix, _ := reader.Peek(6)
		if p.Host != CodexHost || r.Method != http.MethodPost ||
			!bytes.HasPrefix(prefix, []byte("data:")) && !bytes.HasPrefix(prefix, []byte("event:")) {
			return refuse(http.StatusBadGateway, "agent proxy upstream response type refused")
		}
		content = "text/event-stream"
	}
	w.Header().Set("Content-Type", content)
	copyRateLimits(w.Header(), response.Header)
	w.WriteHeader(response.StatusCode)
	controller := http.NewResponseController(w)
	if err := controller.Flush(); err != nil {
		panic(http.ErrAbortHandler)
	}
	if _, err := io.Copy(flushingWriter{w, controller}, reader); err != nil {
		// Returning normally after headers would signal a complete model stream.
		panic(http.ErrAbortHandler)
	}
	return response.StatusCode, upstreamStatus
}

func (p Proxy) validQuery(target *url.URL) bool {
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil {
		return false
	}
	if len(query) == 0 {
		return true
	}
	if p.Host == ClaudeHost {
		return len(query) == 1 && len(query["beta"]) == 1 && query.Get("beta") == "true"
	}
	values := query["client_version"]
	return target.Path == "/backend-api/codex/models" && len(query) == 1 && len(values) == 1 &&
		len(values[0]) <= 64 && strings.IndexFunc(values[0], func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r == '.' || r == '-')
	}) == -1
}

func (p Proxy) upstream(r *http.Request, body []byte, identity Identity) *http.Request {
	host := CodexUpstream
	if p.Host == ClaudeHost {
		host = ClaudeUpstream
	}
	target := url.URL{Scheme: "https", Host: host, Path: r.URL.Path, RawQuery: r.URL.Query().Encode()}
	request, _ := http.NewRequestWithContext(r.Context(), r.Method, target.String(), bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+identity.Access)
	request.Header.Set("User-Agent", "homebox-agent-proxy")
	if r.Method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Accept", "text/event-stream, application/json")
	}
	if p.Host == ClaudeHost {
		request.Header.Set("Anthropic-Version", r.Header.Get("Anthropic-Version"))
		request.Header.Set("Anthropic-Beta", r.Header.Get("Anthropic-Beta"))
	} else {
		request.Header.Set("ChatGPT-Account-ID", identity.Account)
		request.Header.Set("Originator", "codex_cli_rs")
	}
	return request
}

func copyRateLimits(dst, src http.Header) {
	for _, name := range []string{
		"X-Codex-Primary-Used-Percent", "X-Codex-Secondary-Used-Percent",
		"X-Codex-Primary-Window-Minutes", "X-Codex-Secondary-Window-Minutes",
		"Anthropic-Ratelimit-Unified-5h-Utilization", "Anthropic-Ratelimit-Unified-7d-Utilization",
	} {
		if value := src.Get(name); value != "" && len(value) <= 16 {
			if number, err := strconv.ParseFloat(value, 64); err == nil && number >= 0 && number <= 100000 {
				dst.Set(name, value)
			}
		}
	}
}

type flushingWriter struct {
	io.Writer
	controller *http.ResponseController
}

func (w flushingWriter) Write(data []byte) (int, error) {
	n, err := w.Writer.Write(data)
	if err == nil {
		err = w.controller.Flush()
	}
	return n, err
}
