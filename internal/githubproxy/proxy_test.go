package githubproxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPolicy(t *testing.T) {
	for _, tt := range []struct {
		method, target  string
		workflow, allow bool
	}{
		{"GET", "/user", false, true},
		{"GET", "/", false, true},
		{"POST", "/", false, false},
		{"GET", "/repos/owner/repo", false, true},
		{"GET", "/repos/owner/repo/releases/tags/v1.0.0", false, true},
		{"GET", "/repos/owner/repo/actions/runs/1", false, true},
		{"GET", "/repos/owner/repo/actions/runs/1/logs", true, false},
		{"POST", "/user/repos", false, true},
		{"POST", "/orgs/owner/repos", false, true},
		{"POST", "/repos/owner/repo/issues", false, true},
		{"POST", "/repos/owner/repo/issues/1/comments", false, true},
		{"POST", "/repos/owner/repo/pulls", false, true},
		{"POST", "/repos/owner/repo/releases", false, true},
		{"PUT", "/repos/owner/repo/pulls/1/merge", false, true},
		{"POST", "/repos/owner/repo/actions/runs/1/cancel", false, true},
		{"POST", "/repos/owner/repo/actions/runs/1/rerun", false, false},
		{"POST", "/repos/owner/repo/actions/runs/1/rerun-failed-jobs", true, true},
		{"POST", "/repos/owner/repo/actions/workflows/test.yml/dispatches", false, false},
		{"POST", "/repos/owner/repo/actions/workflows/test.yml/dispatches", true, true},
		{"POST", "/repos/owner/repo/dispatches", false, false},
		{"POST", "/repos/owner/repo/dispatches", true, true},
		{"DELETE", "/repos/owner/repo", true, false},
		{"DELETE", "/repos/owner/repo/git/refs/heads/main", true, false},
		{"PATCH", "/repos/owner/repo/git/refs/heads/main", true, false},
		{"PATCH", "/repos/owner/repo", true, false},
		{"PUT", "/repos/owner/repo/rulesets/1", true, false},
		{"PUT", "/repos/owner/repo/branches/main/protection", true, false},
		{"PUT", "/repos/owner/repo/collaborators/agent", true, false},
		{"POST", "/repos/owner/repo/keys", true, false},
		{"POST", "/repos/owner/repo/hooks", true, false},
		{"PUT", "/repos/owner/repo/actions/secrets/secret", true, false},
		{"POST", "/repos/owner/repo/pulls/../keys", true, false},
		{"POST", "/repos/owner/repo/%70ulls", true, false},
		{"POST", "/repos/owner/repo/pulls%2F1/comments", true, false},
	} {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, tt.target, nil)
			r.Host = APIHost
			_, err := (Policy{AllowWorkflows: tt.workflow}).Classify(r, APIHost)
			if (err == nil) != tt.allow {
				t.Fatalf("allow = %t, want %t", err == nil, tt.allow)
			}
		})
	}
}

func TestGraphQL(t *testing.T) {
	for query, allowed := range map[string]bool{
		`{"query":"query { viewer { login } }"}`:                                                                                          true,
		`{"query":"mutation { createRepository(input: {}) { clientMutationId } }"}`:                                                       true,
		`{"query":"mutation { x: createPullRequest(input: {}) { clientMutationId } }"}`:                                                   true,
		`{"query":"mutation { x: deleteRepository(input: {}) { clientMutationId } }"}`:                                                    false,
		`{"query":"mutation { ...unsafe } fragment unsafe on Mutation { deleteRef(input: {}) { clientMutationId } }"}`:                    false,
		`{"query":"mutation A { createIssue(input: {}) { clientMutationId } } mutation B { deleteRef(input: {}) { clientMutationId } }"}`: false,
		`{"query":"subscription { viewer { login } }"}`:                                                                                   false,
		`[{"query":"query { viewer { login } }"}]`:                                                                                        false,
	} {
		t.Run(query, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/graphql", nil)
			_, err := (Proxy{}).authorize(r, API, []byte(query))
			if (err == nil) != allowed {
				t.Fatalf("allow = %t, want %t", err == nil, allowed)
			}
		})
	}
}

func packet(line string) string {
	return fmt.Sprintf("%04x%s", len(line)+4, line)
}

func TestParsePush(t *testing.T) {
	old := strings.Repeat("a", 40)
	newOID := strings.Repeat("b", 40)
	update := old + " " + newOID + " refs/heads/main"
	remove := old + " " + zeroOID + " refs/heads/other"
	for _, tt := range []struct {
		name, body, refusal string
	}{
		{"regular push", packet(update+"\x00 report-status-v2 side-band-64k agent=git/2.53.0") + "0000PACK", ""},
		{"create", packet(zeroOID+" "+newOID+" refs/heads/new") + "0000PACK", ""},
		{"mixed delete", packet(update) + packet(remove) + "0000PACK", "entire push rejected"},
		{"delete", packet(remove) + "0000", "entire push rejected"},
		{"tag", packet(old+" "+newOID+" refs/tags/a") + "0000PACK", "invalid"},
		{"duplicate ref", packet(update) + packet(update) + "0000PACK", "invalid"},
		{"truncated", "0020short", "invalid"},
		{"push options", packet(update+"\x00push-options") + "0000PACK", "unsupported"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			updates, pack, err := ParsePush([]byte(tt.body))
			if tt.refusal == "" {
				if err != nil || len(updates) != 1 || string(pack) != "PACK" {
					t.Fatalf("updates = %v, pack = %q, error = %v", updates, pack, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.refusal) {
				t.Fatalf("error = %v, want %q", err, tt.refusal)
			}
		})
	}
}

type fakeTransport struct {
	base *url.URL
}

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Scheme, r.URL.Host = f.base.Scheme, f.base.Host
	return http.DefaultTransport.RoundTrip(r)
}

type testVerifier func(string, []RefUpdate, []byte) error

func (v testVerifier) Verify(_ context.Context, repository string, updates []RefUpdate, pack []byte, _ bool) error {
	return v(repository, updates, pack)
}

func TestProxyWithFakeGitHub(t *testing.T) {
	push := packet(zeroOID+" "+strings.Repeat("b", 40)+" refs/heads/main") + "0000PACK"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			if r.Header.Get("Authorization") != "Bearer synthetic-upstream-token" {
				t.Error("expected host credential for API request")
			}
		case "/owner/repo.git/git-receive-pack":
			_, token, _ := r.BasicAuth()
			body, _ := io.ReadAll(r.Body)
			if token != "synthetic-upstream-token" || string(body) != push && string(body) != "0000" {
				t.Error("expected host credential and original checked push")
			}
		default:
			t.Errorf("unexpected upstream path %q", r.URL.Path)
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-HTTP-Method-Override") != "" {
			t.Error("unexpected guest header forwarded")
		}
		w.Header().Set("Set-Cookie", "upstream-session=secret")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	proxy := Proxy{
		Token: "synthetic-upstream-token", Transport: fakeTransport{base},
		Verifier: testVerifier(func(repo string, updates []RefUpdate, pack []byte) error {
			if repo != "owner/repo" || len(updates) != 1 || string(pack) != "PACK" {
				return fmt.Errorf("unexpected verification input")
			}
			return nil
		}),
	}
	for _, tt := range []struct {
		method, host, path, body string
		status                   int
	}{
		{"GET", APIHost, "/user", "", 200},
		{"DELETE", APIHost, "/repos/owner/repo", "", 403},
		{"POST", GitHost, "/owner/repo.git/git-receive-pack", push, 200},
		// Git's flush-only probe before a large chunked push.
		{"POST", GitHost, "/owner/repo.git/git-receive-pack", "0000", 200},
		{"POST", GitHost, "/owner/repo.git/git-receive-pack", "00000000", 403},
		{"POST", GitHost, "/owner/repo.git/git-receive-pack", packet(strings.Repeat("b", 40)+" "+zeroOID+" refs/heads/main") + "0000", 403},
	} {
		r := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
		r.Host = tt.host
		r.Header.Set("Authorization", "Bearer "+Placeholder)
		r.Header.Set("Cookie", "guest=1")
		r.Header.Set("X-HTTP-Method-Override", "DELETE")
		w := httptest.NewRecorder()
		proxy.Handler(tt.host).ServeHTTP(w, r)
		if w.Code != tt.status || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s %s returned %d, want %d, body %q", tt.method, tt.path, w.Code, tt.status, w.Body)
		}
	}
}

func TestPushRefusalAudit(t *testing.T) {
	for _, tt := range []struct {
		err    error
		reason string
	}{
		{errWorkerChannel, "worker-channel"},
		{errWorkerUnavailable, "worker-unavailable"},
		{errPackLimits, "pack-limits"},
		{errAncestry, "ancestry"},
		{errors.New("synthetic-private-worker-detail"), "verification"},
	} {
		t.Run(tt.reason, func(t *testing.T) {
			var log bytes.Buffer
			proxy := Proxy{
				Token: "synthetic-private-token", Transport: http.DefaultTransport,
				Log: slog.New(slog.NewJSONHandler(&log, nil)),
				Verifier: testVerifier(func(string, []RefUpdate, []byte) error {
					return tt.err
				}),
			}
			push := packet(zeroOID+" "+strings.Repeat("b", 40)+" refs/heads/private-fixture\x00side-band-64k") + "0000"
			request := httptest.NewRequest(http.MethodPost, "/owner/repo.git/git-receive-pack", strings.NewReader(push))
			request.Host = GitHost
			recorder := httptest.NewRecorder()
			proxy.Handler(GitHost).ServeHTTP(recorder, request)
			if !strings.Contains(log.String(), `"status":403,"reason":"`+tt.reason+`"`) {
				t.Fatalf("missing refusal reason in %s", &log)
			}
			for _, private := range []string{"synthetic-private", "private-fixture", strings.Repeat("b", 40), tt.reason + `"`} {
				if strings.Contains(recorder.Body.String(), private) {
					t.Errorf("guest response included %q: %s", private, recorder.Body)
				}
			}
			for _, private := range []string{"synthetic-private", "private-fixture", strings.Repeat("b", 40)} {
				if strings.Contains(log.String(), private) {
					t.Errorf("audit log included %q: %s", private, &log)
				}
			}
		})
	}
}
