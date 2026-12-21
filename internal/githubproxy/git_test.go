package githubproxy

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifyGitObjects(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is required to exercise the Git object verifier")
	}
	root := t.TempDir()
	source := filepath.Join(root, "source")
	cache := filepath.Join(root, "cache")
	run := func(dir, input string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + root, "GIT_CONFIG_NOSYSTEM=1", "PATH=/usr/bin:/bin"}
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
		return output
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(name string) string {
		t.Helper()
		run(source, "", "add", ".")
		run(source, "", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", name)
		return strings.TrimSpace(string(run(source, "", "rev-parse", "HEAD")))
	}
	run(root, "", "init", "-b", "main", source)
	write("README.md", strings.Repeat("repeated text for a thin delta\n", 8000))
	old := commit("initial")

	run(root, "", "clone", "--bare", source, cache)
	write("README.md", strings.Repeat("repeated text for a thin delta\n", 8000)+"new text\n")
	newOID := commit("fast-forward")
	pack := run(source, newOID+"\n^"+old+"\n", "pack-objects", "--stdout", "--revs", "--thin", "--delta-base-offset")
	if err := os.MkdirAll(filepath.Join(source, ".github", "workflows"), 0700); err != nil {
		t.Fatal(err)
	}
	write(".github/workflows/ci.yml", "name: CI\n")
	workflowOID := commit("add workflow")
	basePack := run(source, newOID+"\n", "pack-objects", "--stdout", "--revs")
	workflowThinPack := run(source, workflowOID+"\n^"+newOID+"\n", "pack-objects", "--stdout", "--revs", "--thin")
	workflowPack := run(source, workflowOID+"\n^"+old+"\n", "pack-objects", "--stdout", "--revs", "--thin")
	run(source, "", "checkout", "--orphan", "rewrite")
	write("README.md", "unrelated history\n")
	rewriteOID := commit("rewrite")
	rewritePack := run(source, rewriteOID+"\n", "pack-objects", "--stdout", "--revs")
	sizeBomb := bytes.Clone(pack)
	binary.BigEndian.PutUint32(sizeBomb[8:12], maxPackObjects+1)
	malformed := bytes.Clone(pack)
	malformed[len(malformed)-1] ^= 0xff

	for _, tt := range []struct {
		name, base, head, refusal string
		data                      []byte
		workflows                 bool
	}{
		{"new commit thin pack", old, newOID, "", pack, false},
		{"new branch", zeroOID, newOID, "", pack, false},
		{"malformed pack", old, newOID, "could not index the incoming Git pack", malformed, false},
		{"pack object count bomb", old, newOID, "could not be verified", sizeBomb, false},
		{"rewrite", old, rewriteOID, "not a verified fast-forward", rewritePack, false},
		{"workflow change", old, workflowOID, "workflow file changes", workflowPack, false},
		{"workflow on new branch", zeroOID, workflowOID, "workflow file changes", workflowPack, false},
		{"workflow opt-in", old, workflowOID, "", workflowPack, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			quarantine, err := makeQuarantine(root)
			if err != nil {
				t.Fatal(err)
			}
			err = verifyGitObjects(context.Background(), git, cache, quarantine, old,
				[]RefUpdate{{Old: tt.base, New: tt.head, Ref: "refs/heads/main"}}, tt.data, tt.workflows)
			if tt.refusal == "" && err != nil || tt.refusal != "" && (err == nil || !strings.Contains(err.Error(), tt.refusal)) {
				t.Fatalf("error = %v, want %q", err, tt.refusal)
			}
		})
	}
	t.Run("trust forwards real Git packs", func(t *testing.T) {
		const path = "/owner/repo.git/git-receive-pack"
		for _, fixture := range []struct {
			name, tip string
			pack      []byte
		}{
			{"fast-forward", newOID, pack},
			{"unrelated history", rewriteOID, rewritePack},
			{"branch deletion", zeroOID, nil},
		} {
			t.Run(fixture.name, func(t *testing.T) {
				body := append([]byte(packet(old+" "+fixture.tip+" refs/heads/main")+"0000"), fixture.pack...)
				p := Proxy{
					Token: "github_pat_synthetic",
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						forwarded, err := io.ReadAll(r.Body)
						if err != nil || !bytes.Equal(forwarded, body) {
							t.Error("upstream received a modified push")
						}
						return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
					}),
				}
				r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
				r.Host = GitHost
				w := httptest.NewRecorder()
				p.Handler(GitHost).ServeHTTP(w, r)
				if w.Code != http.StatusOK {
					t.Errorf("status = %d, want 200", w.Code)
				}
			})
		}
	})

	t.Run("upstream and worker round trip", func(t *testing.T) {
		testGitWorkerRoundTrip(t, root, git, old, newOID, workflowOID, basePack, workflowThinPack)
	})
}

func testGitWorkerRoundTrip(t *testing.T, root, git, old, topic, workflowOID string, basePack, pushPack []byte) {
	t.Helper()
	const repo = "owner/repo"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, token, ok := r.BasicAuth()
		if !ok || token != "worker-test-credential" {
			t.Error("upstream Git request lacked host auth")
		}
		switch r.URL.Path {
		case "/owner/repo.git/info/refs":
			io.WriteString(w, packet("# service=git-upload-pack\n")+"0000"+
				packet(old+" HEAD\x00symref=HEAD:refs/heads/main\n")+
				packet(old+" refs/heads/main\n")+packet(topic+" refs/heads/topic\n")+"0000")
		case "/owner/repo.git/git-upload-pack":
			body, _ := io.ReadAll(r.Body)
			if string(body) != packet("want "+old+"\n")+packet("want "+topic+"\n")+"0000"+packet("done\n") {
				t.Errorf("unexpected Git negotiation body %q", body)
			}
			io.WriteString(w, packet("NAK\n"))
			w.Write(basePack)
		default:
			t.Errorf("unexpected request path %q", r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	client, worker := net.Pipe()
	done := make(chan error, 1)
	go func() {
		defer worker.Close()
		done <- RunWorker(worker, git, root)
	}()
	defer func() {
		client.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	verifier := &PackVerifier{Transport: fakeTransport{base}, Token: "worker-test-credential", OpenWorker: func(context.Context, bool) (net.Conn, error) { return client, nil }}
	err := verifier.Verify(context.Background(), repo,
		[]RefUpdate{{Old: zeroOID, New: workflowOID, Ref: "refs/heads/new-topic"}}, pushPack, false)
	if err != errWorkflow {
		t.Fatalf("workflow change based on a non-default branch: %v", err)
	}
}

func TestGitOutputLimit(t *testing.T) {
	var output gitOutputBuffer
	if n, err := output.Write(make([]byte, maxGitOutput)); n != maxGitOutput || err != nil {
		t.Fatalf("within limit: wrote %d bytes, error %v", n, err)
	}
	if n, err := output.Write([]byte("overflow")); n != 0 || err != errGitVerification {
		t.Fatalf("over limit: wrote %d bytes, error %v", n, err)
	}
}

func TestPackVerifierReplacesBrokenChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	attempt := 0
	verifier := &PackVerifier{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("001e# service=git-upload-pack\n00000000")),
			}, nil
		}),
		OpenWorker: func(_ context.Context, replace bool) (net.Conn, error) {
			t.Helper()
			attempt++
			if replace != (attempt == 2) {
				t.Errorf("attempt %d, replace = %v", attempt, replace)
			}
			client, worker := net.Pipe()
			answer := attempt == 2
			go func() {
				defer worker.Close()
				for _, limit := range []uint32{maxVerificationMetadata, pushBodyLimit, pushBodyLimit} {
					if _, err := readFrame(worker, limit); err != nil {
						return
					}
				}
				if answer {
					_ = writeFrame(worker, []byte("ok"))
				}
			}()
			return client, nil
		},
	}
	updates := []RefUpdate{{Old: zeroOID, New: strings.Repeat("1", 40), Ref: "refs/heads/topic"}}
	if err := verifier.Verify(ctx, "owner/repo", updates, nil, false); err != errWorkerChannel {
		t.Fatalf("interrupted verification: %v", err)
	}
	if err := verifier.Verify(ctx, "owner/repo", updates, nil, false); err != nil {
		t.Fatalf("next verification: %v", err)
	}
}
