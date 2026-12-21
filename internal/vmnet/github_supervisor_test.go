//go:build darwin || linux

package vmnet

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/EmmadUsmani/homebox/internal/confine"
	"github.com/EmmadUsmani/homebox/internal/githubproxy"
)

func TestGitWorkerRecovery(t *testing.T) {
	executable := buildGitWorker(t)
	gateway, child, err := gitSocketPair()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	control, err := gitUnixConn(gateway)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	supervisor := exec.Command(executable, GitSupervisorCommand, t.TempDir())
	supervisor.ExtraFiles = []*os.File{child}
	supervisor.Stderr = &log
	if err := supervisor.Start(); err != nil {
		control.Close()
		t.Fatal(err)
	}
	child.Close()
	done := make(chan error, 1)
	go func() { done <- supervisor.Wait() }()
	t.Cleanup(func() {
		control.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("supervisor shutdown: %v, log %s", err, &log)
			}
		case <-time.After(8 * time.Second):
			supervisor.Process.Kill()
			<-done
			t.Error("supervisor didn't stop when gateway closed its control socket")
		}
		if !strings.Contains(log.String(), `"reason":"worker_exit","status":`) {
			t.Errorf("missing structured worker exit: %s", &log)
		}
		if t.Failed() {
			t.Logf("supervisor log: %s", &log)
		}
	})

	verify := gitPushFixture(t, func(ctx context.Context, replace bool) (net.Conn, error) {
		return requestGitWorker(ctx, control, replace)
	})
	verify()

	// EOF on the request channel makes a real, idle worker exit.
	worker, err := requestGitWorker(t.Context(), control, false)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	if err := worker.(*net.UnixConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if err := worker.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := worker.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("worker exit: got %v, want EOF", err)
	}

	verify()

	replacement, err := requestGitWorker(t.Context(), control, true)
	if err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	verify()
}

func TestGitSupervisorDescriptorThroughGatewaySandbox(t *testing.T) {
	executable := buildGitWorker(t)
	for _, token := range []string{"strict-fixture", "github_pat_synthetic"} {
		mode := githubproxy.ModeForToken(token)
		t.Run(string(mode), func(t *testing.T) {
			testGitHubGatewayDescriptors(t, executable, token, mode)
		})
	}
}

func testGitHubGatewayDescriptors(t *testing.T, executable, token string, mode githubproxy.Mode) {
	t.Helper()
	config, _ := testConfig(t)
	dir, err := filepath.EvalSymlinks(filepath.Dir(config.Socket))
	if err != nil {
		t.Fatal(err)
	}
	config.Socket = filepath.Join(dir, filepath.Base(config.Socket))
	config.HostPIDFile = filepath.Join(dir, filepath.Base(config.HostPIDFile))
	config.PIDFile = filepath.Join(dir, filepath.Base(config.PIDFile))
	config.LogFile = filepath.Join(dir, filepath.Base(config.LogFile))
	wrap, err := confine.Prepare(confine.Rules{
		Daemon: true, RuntimeDir: dir, Executable: executable, GatewaySocket: config.Socket,
		HostPIDFile: config.HostPIDFile, BindTCP: []confine.Bind{{Port: config.SSHPublish.Port}},
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	wrap = append(wrap, executable, "_vmnet")
	cert, key, err := githubproxy.Issue(dir)
	if err != nil {
		t.Fatal(err)
	}
	roots, err := githubproxy.PublicCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	launch := &GitHubLaunch{Cert: cert, Key: key, Roots: roots, Token: token, WorkerDir: filepath.Join(t.TempDir(), "git-worker")}
	agents := &AgentLaunch{Cert: cert, Key: key, Roots: roots, ClaudeToken: "sk-ant-oat01-synthetic"}
	if _, err := SpawnProxies(wrap[0], wrap[1:], config, executable, launch, agents); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := Stop(config.PIDFile); err != nil {
			t.Error(err)
		}
	})
	log, err := os.ReadFile(config.LogFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(log, []byte(`"mode":"`+string(mode)+`"`)) || bytes.Contains(log, []byte(token)) {
		t.Error("gateway log must record the mode without the token")
	}
	if _, err := os.Stat(launch.WorkerDir); mode == githubproxy.Trust && !os.IsNotExist(err) {
		t.Errorf("trust mode should skip worker setup, stat returned %v", err)
	}
}

func buildGitWorker(t *testing.T) string {
	t.Helper()
	if testing.Short() || runtime.GOOS == "linux" && runtime.GOARCH != "amd64" {
		t.Skip("requires the native verifier sandbox")
	}
	executable := filepath.Join(t.TempDir(), "box")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", executable, "./cmd/box")
	cmd.Dir = "../.."
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build box: %v\n%s", err, output)
	}
	return executable
}

type emptyGitRepository struct{}

func (emptyGitRepository) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("001e# service=git-upload-pack\n00000000")),
	}, nil
}

func gitPushFixture(t *testing.T, openWorker func(context.Context, bool) (net.Conn, error)) func() {
	t.Helper()
	dir := t.TempDir()
	runGit := func(input string, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "HOME="+dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("prepare Git fixture with %s: %v", args[0], err)
		}
		return output
	}
	runGit("", "init", "--object-format=sha1", "--template=")
	tree := strings.TrimSpace(string(runGit("", "mktree")))
	identity := "Fixture <fixture@example.invalid> 1700000000 +0000"
	commit := "tree " + tree + "\nauthor " + identity + "\ncommitter " + identity + "\n\nFixture\n"
	tip := strings.TrimSpace(string(runGit(commit, "hash-object", "-t", "commit", "-w", "--stdin")))
	pack := runGit(tip+"\n", "pack-objects", "--revs", "--stdout")
	updates := []githubproxy.RefUpdate{{Old: strings.Repeat("0", 40), New: tip, Ref: "refs/heads/main"}}
	verifier := &githubproxy.PackVerifier{Transport: emptyGitRepository{}, OpenWorker: openWorker}
	return func() {
		t.Helper()
		if err := verifier.Verify(t.Context(), "fixture/repo", updates, pack, false); err != nil {
			t.Fatalf("valid push was refused: %v", err)
		}
	}
}
