package confine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func TestWindowsQEMUArgs(t *testing.T) {
	args := []string{"-machine", "q35,accel=kvm", "-drive", "if=pflash,format=raw,readonly=on,file=original"}
	got, err := windowsQEMUArgs(slices.Clone(args), 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{
		"if=pflash,unit=0,format=raw,readonly=on,file=" + ovmfCode,
		"if=pflash,unit=1,format=raw,file=" + windowsVarsFile,
		"socket,id=homebox-tpm,fd=12",
	} {
		if !slices.Contains(got, arg) {
			t.Errorf("missing %q from %q", arg, got)
		}
	}
	if _, err := windowsQEMUArgs(append(args, "-tpmdev", "emulator,id=tpm0"), 12); err == nil {
		t.Fatal("accepted Lima TPM wiring alongside the confined TPM")
	}
}

func TestWindowsLandlock(t *testing.T) {
	if role := os.Getenv("HOMEBOX_TEST_WINDOWS_POLICY"); role != "" {
		testWindowsPolicy(t, role, os.Getenv("HOMEBOX_TEST_WINDOWS_DIR"))
		return
	}
	if err := LinuxAvailable(); err != nil {
		t.Skip(err)
	}
	for _, role := range []string{"windows-qemu", "linux-qemu", "swtpm", "symlink-vars"} {
		t.Run(role, func(t *testing.T) {
			dir := t.TempDir()
			state := filepath.Join(dir, tpmStateDir)
			if err := os.Mkdir(state, 0700); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{filepath.Join(dir, "other"), filepath.Join(state, "state")} {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			vars := filepath.Join(dir, windowsVarsFile)
			if role == "symlink-vars" {
				if err := os.Symlink("other", vars); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(vars, nil, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestWindowsLandlock$")
			cmd.Env = append(os.Environ(), "HOMEBOX_TEST_WINDOWS_POLICY="+role, "HOMEBOX_TEST_WINDOWS_DIR="+dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

func testWindowsPolicy(t *testing.T, role, dir string) {
	state := filepath.Join(dir, tpmStateDir)
	var err error
	if role == "swtpm" {
		err = installWindowsTPM(state)
	} else {
		err = install(Rules{RuntimeDir: dir, WindowsGuest: role != "linux-qemu"}, "", true)
	}
	if role == "symlink-vars" {
		if err == nil {
			t.Fatal("accepted a symlink as the UEFI variable store")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		path     string
		writable bool
	}{
		{filepath.Join(dir, windowsVarsFile), role == "windows-qemu"},
		{filepath.Join(dir, "other"), false},
		{filepath.Join(state, "state"), role == "swtpm"},
	} {
		f, err := os.OpenFile(check.path, os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		if check.writable && err != nil || !check.writable && !errors.Is(err, unix.EACCES) {
			t.Errorf("write %s, expected writable=%t: %v", filepath.Base(check.path), check.writable, err)
		}
	}
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := unix.Connect(fd, &unix.SockaddrUnix{Name: filepath.Join(dir, "missing.sock")}); !errors.Is(err, unix.EPERM) {
		t.Errorf("connect: expected EPERM, got %v", err)
	}
}
