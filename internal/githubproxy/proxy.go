package githubproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"golang.org/x/time/rate"
)

const (
	pushBodyLimit = 64 << 20
	Placeholder   = "homebox-github-proxy"
)

// PushVerifier verifies all ref updates before any part of a push is sent upstream.
type PushVerifier interface {
	Verify(ctx context.Context, repository string, updates []RefUpdate, pack []byte, allowWorkflows bool) error
}

type Proxy struct {
	Policy    Policy
	Token     string
	Transport http.RoundTripper
	Verifier  PushVerifier
	Log       *slog.Logger
	AuditRate *rate.Limiter
}

func (p Proxy) Handler(authority string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, op, reason := p.serve(w, r, authority)
		if p.Log != nil && (p.AuditRate == nil || p.AuditRate.Allow()) {
			attrs := []any{"host", authority, "operation", string(op), "status", status}
			if op == ReceivePack && reason != "" {
				attrs = append(attrs, "reason", reason)
			}
			p.Log.Info("GitHub proxy", attrs...)
		}
	})
}

func (p Proxy) serve(w http.ResponseWriter, r *http.Request, authority string) (int, Operation, string) {
	op, err := p.Policy.Classify(r, authority)
	if err != nil || r.Header.Get("Content-Encoding") != "" {
		http.Error(w, denied.Error(), http.StatusForbidden)
		return http.StatusForbidden, op, "policy"
	}
	if p.Token == "" || p.Transport == nil {
		http.Error(w, "GitHub proxy unavailable", http.StatusServiceUnavailable)
		return http.StatusServiceUnavailable, op, "proxy-unavailable"
	}
	limit := int64(apiBodyLimit)
	if op == ReceivePack {
		limit = pushBodyLimit
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		http.Error(w, "GitHub request body refused", http.StatusRequestEntityTooLarge)
		return http.StatusRequestEntityTooLarge, op, "request-body"
	}
	checkedBody, err := p.authorize(r, op, body)
	if err != nil {
		reason := ""
		if op == ReceivePack {
			err, reason = pushRefusalDetails(err)
		}
		if op == ReceivePack && wantsSideband(body) {
			w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
			message := "\x03" + err.Error() + "\n"
			fmt.Fprintf(w, "%04x%s0000", len(message)+4, message)
		} else {
			http.Error(w, err.Error(), http.StatusForbidden)
		}
		return http.StatusForbidden, op, reason
	}

	target := r.URL.RequestURI()
	if op == Discovery || op == UploadPack || op == ReceivePack {
		parts := strings.SplitN(r.URL.Path[1:], "/", 3)
		target = "/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + ".git/" + parts[2]
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
	}
	upstream, err := http.NewRequestWithContext(r.Context(), r.Method, "https://"+authority+target, bytes.NewReader(checkedBody))
	if err != nil {
		http.Error(w, denied.Error(), http.StatusForbidden)
		return http.StatusForbidden, op, "policy"
	}
	for _, key := range []string{"Accept", "Git-Protocol", "User-Agent"} {
		if value := r.Header.Get(key); value != "" {
			upstream.Header.Set(key, value)
		}
	}
	switch op {
	case UploadPack:
		upstream.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	case ReceivePack:
		upstream.Header.Set("Content-Type", "application/x-git-receive-pack-request")
	case API:
		upstream.Header.Set("Content-Type", "application/json")
	}
	response, err := p.roundTrip(upstream, op)
	if errors.Is(err, errReleaseNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return http.StatusNotFound, op, "upstream-status"
	}
	if err != nil {
		http.Error(w, "GitHub upstream unavailable", http.StatusBadGateway)
		return http.StatusBadGateway, op, "upstream-unavailable"
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		http.Error(w, "GitHub upstream redirect refused", http.StatusBadGateway)
		return http.StatusBadGateway, op, "upstream-redirect"
	}
	headers := []string{"Content-Type", "Content-Encoding"}
	switch op {
	case Archive, ReleaseFile, ReleaseAsset:
		headers = append(headers, "Content-Disposition")
	default:
		headers = append(headers, "Link", "X-OAuth-Scopes", "X-Accepted-OAuth-Scopes", "Retry-After", "X-RateLimit-Remaining", "X-RateLimit-Reset")
	}
	for _, key := range headers {
		for _, value := range response.Header.Values(key) {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(response.StatusCode)
	if _, err := io.Copy(w, response.Body); err != nil {
		// Headers are committed. A normal return would mark a truncated stream complete.
		panic(http.ErrAbortHandler)
	}
	reason := ""
	if response.StatusCode >= 400 {
		reason = "upstream-status"
	}
	return response.StatusCode, op, reason
}

func (p Proxy) authenticatedRequest(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, denied
	}
	switch req.URL.Host {
	case GitHost:
		req.SetBasicAuth("x-access-token", p.Token)
	case APIHost:
		req.Header.Set("Authorization", "Bearer "+p.Token)
	default:
		return nil, denied
	}
	return p.Transport.RoundTrip(req)
}

func (p Proxy) authorize(r *http.Request, op Operation, body []byte) ([]byte, error) {
	switch op {
	case Archive, ReleaseFile, ReleaseAsset:
		if len(body) != 0 {
			return nil, denied
		}
	case API:
		if r.URL.Path == "/graphql" {
			// Forward the same JSON interpretation that was checked locally.
			var envelope struct {
				Query         string          `json:"query"`
				Variables     json.RawMessage `json:"variables,omitempty"`
				OperationName string          `json:"operationName,omitempty"`
			}
			if err := json.Unmarshal(body, &envelope); err != nil {
				return nil, denied
			}
			var err error
			body, err = json.Marshal(envelope)
			if err != nil {
				return nil, denied
			}
		}
		return body, authorizeAPI(r, body)
	case ReceivePack:
		// Before a chunked push larger than http.postBuffer, Git sends a
		// flush-only probe. It carries no ref commands, so GitHub changes
		// nothing; the real push that follows is parsed and verified.
		if string(body) == "0000" {
			return body, nil
		}
		updates, pack, err := ParsePush(body)
		if err != nil {
			return nil, err
		}
		if p.Verifier == nil {
			return nil, errVerifierMissing
		}
		repo := strings.TrimSuffix(strings.TrimSuffix(r.URL.Path[1:], "/git-receive-pack"), ".git")
		if err := p.Verifier.Verify(r.Context(), repo, updates, pack, p.Policy.AllowWorkflows); err != nil {
			return nil, err
		}
	}
	return body, nil
}

func wantsSideband(body []byte) bool {
	line, _, err := readPacket(body)
	if err != nil {
		return false
	}
	_, capabilities, ok := bytes.Cut(line, []byte{0})
	if !ok {
		return false
	}
	for _, capability := range bytes.Fields(capabilities) {
		if string(capability) == "side-band-64k" {
			return true
		}
	}
	return false
}
