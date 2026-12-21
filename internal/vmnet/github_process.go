//go:build darwin || linux

package vmnet

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"golang.org/x/sys/unix"
)

const gitWorkerAddressSpace = 2 << 30

func startGitHub(executable string, launch *GitHubLaunch, daemon *exec.Cmd) (func(), error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	var gateway *os.File
	if githubproxy.ModeForToken(launch.Token) == githubproxy.Strict {
		gateway, err = startGitSupervisor(executable, launch.WorkerDir, daemon.Stderr)
		if err != nil {
			reader.Close()
			writer.Close()
			return nil, err
		}
	}
	daemon.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	// Keep the supervisor's descriptor slot reserved for agent proxy launches.
	daemon.ExtraFiles = []*os.File{reader, gateway}
	go func() {
		defer writer.Close()
		_ = json.NewEncoder(writer).Encode(launch)
	}()
	return func() {
		reader.Close()
		if gateway != nil {
			gateway.Close()
		}
	}, nil
}

func startGitSupervisor(executable, root string, stderr io.Writer) (*os.File, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("Git verifier needs an absolute worker directory")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("Git verifier directory must be private and owned by the launcher")
	}
	gateway, control, err := gitSocketPair()
	if err != nil {
		return nil, err
	}
	defer control.Close()
	supervisor := exec.Command(executable, GitSupervisorCommand, root)
	supervisor.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	supervisor.Dir = "/"
	supervisor.ExtraFiles = []*os.File{control}
	supervisor.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	supervisor.Stderr = stderr
	if err := supervisor.Start(); err != nil {
		gateway.Close()
		return nil, err
	}
	go func() {
		if err := supervisor.Wait(); err != nil {
			fmt.Fprintln(stderr, "Git verifier supervisor exited:", err)
		}
	}()
	return gateway, nil
}

func RunGitWorker(git, root string) error {
	limits := []struct {
		resource int
		value    uint64
	}{
		{unix.RLIMIT_FSIZE, 256 << 20},
		{unix.RLIMIT_CORE, 0},
	}
	if runtime.GOOS == "linux" {
		if err := unix.Setrlimit(unix.RLIMIT_AS, &unix.Rlimit{Cur: gitWorkerAddressSpace, Max: gitWorkerAddressSpace}); err != nil {
			return fmt.Errorf("apply Git verifier address space limit: %w", err)
		}
	}
	for _, limit := range limits {
		if err := unix.Setrlimit(limit.resource, &unix.Rlimit{Cur: limit.value, Max: limit.value}); err != nil {
			return fmt.Errorf("apply Git verifier resource limit %d: %w", limit.resource, err)
		}
	}
	channel := os.NewFile(3, "Git verification channel")
	defer channel.Close()
	unix.CloseOnExec(3)
	if _, err := channel.Write([]byte{1}); err != nil {
		return err
	}
	err := githubproxy.RunWorker(channel, git, root)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
