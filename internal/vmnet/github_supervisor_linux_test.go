package vmnet

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestGitWorkerAddressSpace(t *testing.T) {
	executable := buildGitWorker(t)
	t.Setenv("GOMAXPROCS", "24")
	t.Setenv("MALLOC_ARENA_MAX", "192")
	worker, err := startGitWorker(executable, t.TempDir(), slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.stop)

	pid := worker.process.Pid
	var limit unix.Rlimit
	if err := unix.Prlimit(pid, unix.RLIMIT_AS, nil, &limit); err != nil {
		t.Fatal(err)
	}
	if limit.Cur != gitWorkerAddressSpace || limit.Max != gitWorkerAddressSpace {
		t.Fatalf("RLIMIT_AS = %+v, want a hard and soft limit of %d", limit, gitWorkerAddressSpace)
	}
	environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Split(string(environ), "\x00")
	for _, entry := range []string{"GOMAXPROCS=2", "MALLOC_ARENA_MAX=2"} {
		if !slices.Contains(env, entry) {
			t.Errorf("worker didn't start with %s", entry)
		}
	}
	gitPushFixture(t, func(context.Context, bool) (net.Conn, error) {
		return net.FileConn(worker.channel)
	})()
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	_, value, ok := strings.Cut(string(status), "\nVmSize:")
	var size uint64
	if !ok {
		t.Fatal("no worker VmSize in /proc status")
	}
	if _, err := fmt.Sscanf(value, "%d kB", &size); err != nil {
		t.Fatal(err)
	}
	t.Logf("worker VmSize after verifying a pack: %d KiB", size)
	if size<<10 > limit.Cur-(256<<20) {
		t.Fatalf("worker VmSize %d KiB leaves less than 256 MiB for heap growth and thread stacks", size)
	}
}
