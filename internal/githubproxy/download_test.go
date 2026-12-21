package githubproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDownloadProxy(t *testing.T) {
	const (
		latestDownload = "/owner/repo/releases/latest/download/"
		latestRelease  = "/repos/owner/repo/releases/latest"
		taggedRelease  = "/repos/owner/repo/releases/tags/v1"
		assetPath      = "/repos/owner/repo/releases/assets/123"
		assetURL       = "https://" + ReleaseAssetHost + "/github-production-release-asset/456/fixture?signature=synthetic"
		zipURL         = "https://" + ArchiveHost + "/Owner/Repo/legacy.zip/refs/heads/main?token=synthetic"
		tarURL         = "https://" + ArchiveHost + "/owner/repo/tar.gz/refs/heads/test/branch?token=synthetic"
	)
	for _, tt := range []struct {
		name, host, path, metadata, upstream, redirect, accept string
		status, requests                                       int
	}{
		{"API asset", APIHost, assetPath, "", assetPath, assetURL, binaryAsset, 200, 2},
		{"API streamed asset", APIHost, assetPath, "", assetPath, "", binaryAsset, 200, 1},
		{"web asset", GitHost, "/owner/repo/releases/download/v1/fixture.txt", taggedRelease, assetPath, assetURL, "", 200, 3},
		{"latest web asset", GitHost, latestDownload + "fixture.txt", latestRelease, assetPath, assetURL, "", 200, 3},
		{"no latest release", GitHost, latestDownload + "fixture.txt", latestRelease, "", "", "", 404, 1},
		{"missing latest asset", GitHost, latestDownload + "Fixture.txt", latestRelease, "", "", "", 404, 1},
		{"zipball", APIHost, "/repos/owner/repo/zipball/main", "", "/repos/owner/repo/zipball/main", zipURL, "", 200, 2},
		{"web archive", GitHost, "/owner/repo/archive/refs/heads/test/branch.tar.gz", "", "/owner/repo/archive/refs/heads/test/branch.tar.gz", tarURL, "", 200, 2},
		{"unrelated API redirect", APIHost, "/user", "", "/user", assetURL, binaryAsset, 502, 1},
		{"metadata redirect", APIHost, assetPath, "", assetPath, assetURL, "application/json", 502, 1},
		{"wrong archive repository", APIHost, "/repos/owner/repo/zipball/main", "", "/repos/owner/repo/zipball/main", "https://" + ArchiveHost + "/owner/other/legacy.zip/main", "", 502, 1},
		{"wrong archive format", APIHost, "/repos/owner/repo/zipball/main", "", "/repos/owner/repo/zipball/main", tarURL, "", 502, 1},
		{"redirect scheme", APIHost, assetPath, "", assetPath, strings.Replace(assetURL, "https:", "http:", 1), binaryAsset, 502, 1},
		{"redirect authority", APIHost, assetPath, "", assetPath, strings.Replace(assetURL, ReleaseAssetHost, ReleaseAssetHost+".example.com", 1), binaryAsset, 502, 1},
		{"redirect userinfo", APIHost, assetPath, "", assetPath, strings.Replace(assetURL, ReleaseAssetHost, "synthetic@"+ReleaseAssetHost, 1), binaryAsset, 502, 1},
		{"redirect port", APIHost, assetPath, "", assetPath, strings.Replace(assetURL, ReleaseAssetHost, ReleaseAssetHost+":443", 1), binaryAsset, 502, 1},
		{"redirect path", APIHost, assetPath, "", assetPath, strings.Replace(assetURL, "/456/fixture", "/456/../fixture", 1), binaryAsset, 502, 1},
		{"CDN redirect", APIHost, assetPath, "", assetPath, assetURL, binaryAsset, 502, 2},
		{"CDN error", APIHost, assetPath, "", assetPath, assetURL, binaryAsset, 502, 2},
		{"missing web asset", GitHost, "/owner/repo/releases/download/v1/missing.txt", taggedRelease, "", "", "", 404, 1},
	} {
		for _, token := range []string{"host-token", "github_pat_synthetic"} {
			t.Run(string(ModeForToken(token))+"/"+tt.name, func(t *testing.T) {
				requests := 0
				p := Proxy{Token: token, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					requests++
					response := &http.Response{StatusCode: 200, Header: make(http.Header), Body: http.NoBody}
					switch r.URL.Host {
					case GitHost, APIHost:
						if r.URL.Host == GitHost {
							_, got, _ := r.BasicAuth()
							if got != token {
								t.Error("missing GitHub credential")
							}
						} else if r.Header.Get("Authorization") != "Bearer "+token {
							t.Error("missing API credential")
						}
						if r.URL.Path == tt.metadata {
							if r.URL.Host != APIHost || r.Method != http.MethodGet || r.URL.RawQuery != "" || r.Header.Get("Accept") != "application/vnd.github+json" {
								t.Error("unexpected release metadata request")
							}
							if tt.name == "no latest release" {
								response.StatusCode = http.StatusNotFound
								return response, nil
							}
							response.Body = io.NopCloser(strings.NewReader(`{"assets":[{"id":123,"name":"fixture.txt","url":"https://ignored.invalid"}]}`))
							return response, nil
						}
						if r.URL.Path != tt.upstream || (tt.host == GitHost && r.URL.Path == assetPath && r.Header.Get("Accept") != binaryAsset) {
							t.Error("unexpected GitHub request")
						}
						if tt.name == "API streamed asset" {
							response.Header.Set("Content-Disposition", "attachment; filename=fixture.txt")
							response.Body = io.NopCloser(strings.NewReader("fixture"))
							return response, nil
						}
						response.StatusCode = 302
						response.Header.Set("Location", tt.redirect)
					case ReleaseAssetHost, ArchiveHost:
						if r.URL.String() != tt.redirect || r.Method != "GET" || len(r.Header) != 0 {
							t.Error("download did not use a fresh credential-free request")
						}
						response.Header.Set("Content-Disposition", "attachment; filename=fixture.txt")
						response.Header.Set("Location", "https://example.invalid/?signature=synthetic")
						response.Header.Set("Link", "<https://example.invalid/?signature=synthetic>")
						response.Header.Set("Set-Cookie", "synthetic")
						response.Body = io.NopCloser(strings.NewReader("fixture"))
						switch tt.name {
						case "CDN redirect":
							response.StatusCode = 302
						case "CDN error":
							response.StatusCode = 403
							response.Body = io.NopCloser(strings.NewReader("signature=synthetic"))
						}
					default:
						t.Error("unexpected upstream authority")
					}
					return response, nil
				})}
				req := httptest.NewRequest(http.MethodGet, tt.path, nil)
				req.Host = tt.host
				req.Header.Set("Accept", tt.accept)
				req.Header.Set("Authorization", "Bearer "+Placeholder)
				req.Header.Set("Cookie", "guest=1")
				w := httptest.NewRecorder()
				p.Handler(tt.host).ServeHTTP(w, req)
				if w.Code != tt.status || requests != tt.requests {
					t.Errorf("status %d and %d requests, want %d and %d", w.Code, requests, tt.status, tt.requests)
				}
				if w.Header().Get("Location") != "" || w.Header().Get("Link") != "" || w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String(), "signature=") {
					t.Error("response exposed upstream download data")
				}
				if tt.status == 200 && (w.Body.String() != "fixture" || w.Header().Get("Content-Disposition") == "") {
					t.Error("missing fixture or download filename")
				}
			})
		}
	}
}

func TestStrictDownloadRoutesRejectOrOmitCredentials(t *testing.T) {
	for _, tt := range []struct {
		host, method, path, body string
		status                   int
	}{
		{APIHost, "GET", "/repos/owner/repo/zipball?token=guest", "", 200},
		{APIHost, "GET", "/repos/owner/repo/tarball/main", "body", 403},
		{APIHost, "POST", "/repos/owner/repo/releases/assets/123", "", 200},
		{APIHost, "DELETE", "/repos/owner/repo/releases/assets/123", "", 403},
		{APIHost, "GET", "/repos/owner/repo/releases/assets/recent", "", 200},
		{GitHost, "GET", "/owner/repo/archive/refs/heads/main.txt", "", 200},
		{GitHost, "GET", "/owner/repo/releases/download/v1/%2e%2e", "", 403},
		{GitHost, "POST", "/owner/repo/releases/download/v1/fixture.txt", "", 200},
		{GitHost, "GET", "/owner/repo/releases/latest/download/..", "", 403},
		{GitHost, "GET", "/owner/repo/releases/latest/download/dir%2Ffixture.txt", "", 403},
		{GitHost, "GET", "/owner/repo/releases/latest/download/dir/fixture.txt", "", 200},
		{GitHost, "GET", "/owner/repo/releases/latest/download/fixture.txt?token=guest", "", 200},
		{GitHost, "HEAD", "/owner/repo/releases/latest/download/fixture.txt", "", 200},
		{GitHost, "POST", "/owner/repo/releases/latest/download/fixture.txt", "", 200},
		{ArchiveHost, "GET", "/owner/repo/zip/main", "", 403},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Host = tt.host
			w := httptest.NewRecorder()
			p := Proxy{Token: "host-token", Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if tt.status == 403 || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected upstream request or credential")
				}
				return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
			})}
			p.Handler(tt.host).ServeHTTP(w, req)
			if w.Code != tt.status {
				t.Errorf("status %d, want %d", w.Code, tt.status)
			}
		})
	}
}

func TestInterruptedDownloadFailsClientRead(t *testing.T) {
	p := Proxy{Token: "host-token", Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(io.MultiReader(strings.NewReader(strings.Repeat("a", 8192)), iotest.ErrReader(io.ErrUnexpectedEOF))),
		}, nil
	})}
	server := httptest.NewServer(p.Handler(APIHost))
	defer server.Close()
	req, err := http.NewRequest(http.MethodGet, server.URL+"/repos/owner/repo/zipball/main", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = APIHost
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.ReadAll(response.Body); err == nil {
		t.Fatal("client accepted a truncated archive")
	}
}
