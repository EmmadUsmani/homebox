package agentproxy

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestProxyRefusesOtherAuthoritiesAndRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, host, method, target, auth string
	}{
		{"other host", "another.invalid", "POST", "/v1/messages", Placeholder},
		{"absolute authority", ClaudeHost, "POST", "https://claude.homebox.invalid/v1/messages", Placeholder},
		{"encoded path", ClaudeHost, "POST", "/v1/%6dessages", Placeholder},
		{"credentials route", ClaudeHost, "POST", "/oauth/token", Placeholder},
		{"unreviewed query", ClaudeHost, "POST", "/v1/messages?beta=true&store=1", Placeholder},
		{"wrong token", ClaudeHost, "POST", "/v1/messages", "bad"},
		{"wrong method", ClaudeHost, "GET", "/v1/messages", Placeholder},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := Proxy{Host: ClaudeHost, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("refused request reached upstream")
				return nil, nil
			})}
			request := httptest.NewRequest(tc.method, tc.target, strings.NewReader("{}"))
			request.Host = tc.host
			request.TLS = &tls.ConnectionState{ServerName: ClaudeHost}
			request.Header.Set("Authorization", "Bearer "+tc.auth)
			request.Header.Set("Content-Type", "application/json")
			result := httptest.NewRecorder()
			proxy.ServeHTTP(result, request)
			if result.Code != http.StatusForbidden {
				t.Fatalf("refusal status = %d", result.Code)
			}
		})
	}
}

func TestClaudeUsesOnlyHostCredentialAndStreams(t *testing.T) {
	const secret = "sk-ant-oat01-fixture"
	proxy := Proxy{Host: ClaudeHost, Credentials: ClaudeToken(secret), Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.anthropic.com/v1/messages?beta=true" ||
			r.Header.Get("Authorization") != "Bearer "+secret || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Anthropic-Beta") != "oauth-fixture" {
			t.Fatal("upstream authority, credential or header policy mismatch")
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": {"text/event-stream"}, "Set-Cookie": {secret}},
			Body:       io.NopCloser(strings.NewReader("data: fixture\n\n")),
		}, nil
	})}
	request := httptest.NewRequest("POST", "/v1/messages?beta=true", strings.NewReader("{}"))
	request.Host = ClaudeHost
	request.TLS = &tls.ConnectionState{ServerName: ClaudeHost}
	request.Header.Set("Authorization", "Bearer "+Placeholder)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Anthropic-Beta", "oauth-fixture")
	request.Header.Set("Cookie", "guest")
	result := httptest.NewRecorder()
	proxy.ServeHTTP(result, request)
	if result.Code != 200 || !result.Flushed || result.Body.String() != "data: fixture\n\n" ||
		result.Header().Get("Set-Cookie") != "" {
		t.Fatal("guest response failed streaming or leaked an upstream header")
	}
}

func TestCodexCanonicalizesUntypedEventStream(t *testing.T) {
	proxy := Proxy{
		Host:        CodexHost,
		Credentials: fixedCodexIdentity{},
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://chatgpt.com/backend-api/codex/responses" ||
				r.Header.Get("ChatGPT-Account-ID") != "host-account" {
				t.Fatal("Codex identity reached the wrong authority")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}},
				Body: io.NopCloser(strings.NewReader("event: response.completed\ndata: {}\n\n"))}, nil
		}),
	}
	request := httptest.NewRequest("POST", "/backend-api/codex/responses", strings.NewReader("{}"))
	request.Host = CodexHost
	request.TLS = &tls.ConnectionState{ServerName: CodexHost}
	request.Header.Set("Authorization", "Bearer "+Placeholder)
	request.Header.Set("ChatGPT-Account-ID", "guest-account")
	request.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	proxy.ServeHTTP(result, request)
	if result.Code != 200 || result.Header().Get("Content-Type") != "text/event-stream" ||
		!strings.HasPrefix(result.Body.String(), "event: response.completed") {
		t.Fatal("Codex event stream was not preserved")
	}
}

type fixedCodexIdentity struct{ ClaudeToken }

func (fixedCodexIdentity) Identity() (Identity, error) {
	return Identity{Access: "host-access", Account: "host-account"}, nil
}

func TestInterruptedModelStreamFailsClientRead(t *testing.T) {
	proxy := Proxy{Host: CodexHost, Credentials: fixedCodexIdentity{}, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(io.MultiReader(strings.NewReader("data: partial\n\n"), iotest.ErrReader(io.ErrUnexpectedEOF))),
		}, nil
	})}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.TLS = &tls.ConnectionState{ServerName: CodexHost}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	req, err := http.NewRequest(http.MethodPost, server.URL+"/backend-api/codex/responses", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = CodexHost
	req.Header.Set("Authorization", "Bearer "+Placeholder)
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "data: partial\n\n" || err == nil {
		t.Fatalf("expected interrupted stream, got status %d, body %q, error %v", resp.StatusCode, body, err)
	}
}
