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

	"github.com/EmmadUsmani/homebox/internal/confine"
	"github.com/EmmadUsmani/homebox/internal/githubproxy"
	"golang.org/x/sys/unix"
)

func startGitHub(config Config, executable string, launch *GitHubLaunch, daemon *exec.Cmd) (func(), error) {
	root := filepath.Join(filepath.Dir(config.Socket), "git-worker")
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	worker, err := confine.GitWorkerCommand(executable, root)
	if err != nil {
		return nil, err
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	for _, fd := range fds {
		unix.CloseOnExec(fd)
	}
	gateway := os.NewFile(uintptr(fds[0]), "Git verification channel")
	channel := os.NewFile(uintptr(fds[1]), "Git verification channel")
	defer channel.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		gateway.Close()
		return nil, err
	}
	worker.ExtraFiles = []*os.File{channel}
	worker.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	worker.Stderr = daemon.Stderr
	if err := worker.Start(); err != nil {
		reader.Close()
		writer.Close()
		gateway.Close()
		return nil, err
	}
	go func() {
		if err := worker.Wait(); err != nil {
			fmt.Fprintln(daemon.Stderr, "Git verifier exited:", err)
		}
	}()
	daemon.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	daemon.ExtraFiles = []*os.File{reader, gateway}
	go func() {
		defer writer.Close()
		json.NewEncoder(writer).Encode(launch)
	}()
	return func() {
		reader.Close()
		gateway.Close()
	}, nil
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
		if err := unix.Setrlimit(unix.RLIMIT_AS, &unix.Rlimit{Cur: 2 << 30, Max: 2 << 30}); err != nil {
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
