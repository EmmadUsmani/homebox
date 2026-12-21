package confine

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

func GitWorkerCommand(executable, root string) (*exec.Cmd, error) {
	command := exec.Command(executable, "_git-worker-sandbox", "/usr/bin/git", root)
	command.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + root, "TMPDIR=" + root, "GOMAXPROCS=2", "MALLOC_ARENA_MAX=2"}
	return command, nil
}

// DispatchGitWorker applies Landlock and seccomp before exec so every worker
// thread and Git child inherits the same restrictions.
func DispatchGitWorker(args []string) (bool, error) {
	if len(args) != 4 || args[1] != "_git-worker-sandbox" {
		return false, nil
	}
	runtime.LockOSThread()
	if err := LinuxAvailable(); err != nil {
		return true, err
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return true, err
	}
	attrs := [3]uint64{(1 << 16) - 1, bindTCP | connectTCP,
		unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attrs)), unsafe.Sizeof(attrs), 0)
	if errno != 0 {
		return true, errno
	}
	defer unix.Close(int(fd))
	exe, err := os.Executable()
	if err != nil {
		return true, err
	}
	for _, rule := range []struct {
		path string
		perm uint64
	}{
		{exe, execute}, {args[2], execute}, {args[3], readTree | writeTree},
		{"/usr/lib", readTree}, {"/lib64/ld-linux-x86-64.so.2", execute},
		{"/etc/ld.so.cache", readFile}, {"/dev/null", readFile | writeFile},
	} {
		if err := addFileRule(fd, rule.path, rule.perm); err != nil {
			return true, fmt.Errorf("Git verifier file rule: %w", err)
		}
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		return true, errno
	}
	if err := installSocketFilterMode(false, false, true); err != nil {
		return true, err
	}
	return true, unix.Exec(exe, []string{exe, "_git-worker", args[2], args[3]}, os.Environ())
}
