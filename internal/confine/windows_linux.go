//go:build linux

package confine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	windowsVarsFile = "ovmf-vars.fd"

	tpmStateDir     = "tpm-state"
	tpmCommand      = "_confine-swtpm"
	swtpmExecutable = "/usr/bin/swtpm"
	ovmfCode        = "/usr/share/OVMF/OVMF_CODE_4M.ms.fd"
	ovmfVars        = "/usr/share/OVMF/OVMF_VARS_4M.ms.fd"
)

func prepareWindowsFirmware(dir string) error {
	template, err := os.ReadFile(ovmfVars)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, windowsVarsFile)
	f, err := os.CreateTemp(dir, ".ovmf-vars-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(template)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	if err := unix.Renameat2(unix.AT_FDCWD, f.Name(), unix.AT_FDCWD, path, unix.RENAME_NOREPLACE); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(template)) {
		return fmt.Errorf("invalid Windows UEFI variable store")
	}
	return nil
}

func windowsQEMUArgs(args []string, tpmFD int, runtimeDir string) ([]string, error) {
	firmware, answer := -1, -1
	limaDisk := "file=" + filepath.Join(runtimeDir, "disk") + ",if=virtio,discard=on"
	limaInstaller := "file=" + filepath.Join(runtimeDir, "iso") + ",format=raw,media=cdrom,readonly=on"
	limaAnswer := "file=" + filepath.Join(runtimeDir, "cidata.iso") + ",format=raw,media=cdrom,readonly=on"
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-drive":
			switch args[i+1] {
			case limaDisk:
				args[i+1] = "file=disk,if=ide,index=0,format=qcow2,discard=on"
			case limaInstaller:
				args[i+1] = "file=homebox-windows-install.qcow2,format=qcow2,media=cdrom,readonly=on"
			}
			if strings.HasPrefix(args[i+1], "if=pflash,") {
				if firmware >= 0 || !strings.HasPrefix(args[i+1], "if=pflash,format=raw,readonly=on,file=") {
					return nil, fmt.Errorf("unexpected Windows pflash drive")
				}
				firmware = i + 1
			}
			driveFile, _, _ := strings.Cut(strings.TrimPrefix(args[i+1], "file="), ",")
			if filepath.Base(driveFile) == "cidata.iso" {
				if args[i+1] != limaAnswer {
					return nil, fmt.Errorf("unexpected Lima Windows answer drive")
				}
				if answer >= 0 {
					return nil, fmt.Errorf("duplicate Lima Windows answer media")
				}
				answer = i + 1
			}
		case "-device":
			if strings.HasPrefix(args[i+1], "virtio-net-pci,netdev=net0,") {
				args[i+1] = "e1000e,netdev=net0,mac=" + WindowsSSHMAC
			} else if strings.HasPrefix(args[i+1], "virtio-net-pci,netdev=net1,") {
				args[i+1] = "e1000e," + strings.TrimPrefix(args[i+1], "virtio-net-pci,")
			}
		case "-vga":
			if args[i+1] == "none" {
				args[i], args[i+1] = "-device", "VGA"
			}
		case "-boot":
			if strings.HasPrefix(args[i+1], "order=d,") {
				args[i+1] = "order=c,once=d"
			}
		case "-tpmdev":
			return nil, fmt.Errorf("disable Lima TPM wiring for the confined Windows launch")
		}
	}
	if firmware < 0 {
		return nil, fmt.Errorf("missing read-only Lima firmware drive")
	}
	if answer >= 0 {
		info, err := os.Lstat(filepath.Join(runtimeDir, WindowsAnswerMedia))
		if err != nil {
			return nil, fmt.Errorf("read Windows answer media: %w", err)
		}
		stat := info.Sys().(*syscall.Stat_t)
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Geteuid()) || stat.Nlink != 1 {
			return nil, fmt.Errorf("Windows answer media must be a private, owned regular file")
		}
		args[answer] = "file=" + WindowsAnswerMedia + ",format=raw,media=cdrom,readonly=on"
	}
	args[firmware] = "if=pflash,unit=0,format=raw,readonly=on,file=" + ovmfCode
	return append(args,
		"-machine", "smm=on",
		"-global", "driver=cfi.pflash01,property=secure,value=on",
		"-drive", "if=pflash,unit=1,format=raw,file="+windowsVarsFile,
		"-chardev", fmt.Sprintf("socket,id=homebox-tpm,fd=%d", tpmFD),
		"-tpmdev", "emulator,id=homebox-tpm,chardev=homebox-tpm",
		"-device", "tpm-tis,tpmdev=homebox-tpm",
	), nil
}

// The child receives only its end of a connected Unix stream. It binds no
// socket and exits when QEMU closes the control channel.
func startWindowsTPM(profile string, rules Rules) (*os.File, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	qemu := os.NewFile(uintptr(fds[0]), "qemu TPM")
	child := os.NewFile(uintptr(fds[1]), "swtpm control")
	defer child.Close()
	cmd := exec.Command(rules.Launcher, tpmCommand, profile)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.ExtraFiles = []*os.File{child}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		qemu.Close()
		return nil, err
	}
	cmd.Process.Release()
	return qemu, nil
}

func runWindowsTPM(profile string) error {
	rules, err := readRules(profile)
	if err != nil {
		return err
	}
	if !rules.WindowsGuest || rules.Daemon {
		return fmt.Errorf("swtpm requires a Windows launch policy")
	}
	state := filepath.Join(filepath.Dir(profile), tpmStateDir)
	if err := installWindowsTPM(state); err != nil {
		return err
	}
	if err := os.Chdir(state); err != nil {
		return err
	}
	// In particular, do not pass along Lima's inherited gateway descriptor.
	if err := unix.CloseRange(4, ^uint(0), unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return err
	}
	return unix.Exec(swtpmExecutable, []string{"swtpm", "socket", "--tpm2",
		"--ctrl", "type=unixio,clientfd=3,terminate",
		"--tpmstate", "dir=.,mode=0600,lock",
		"--seccomp", "action=kill",
	}, []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"})
}

func installWindowsTPM(state string) error {
	fd, err := newRuleset(bindTCP | connectTCP)
	if err != nil {
		return err
	}
	defer unix.Close(int(fd))
	if err := addVerifiedRule(fd, state, readTree|writeTree, unix.S_IFDIR); err != nil {
		return err
	}
	if err := addFileRules(fd, []fileRule{
		{swtpmExecutable, execute},
		{"/usr/lib", readTree},
		{"/lib64/ld-linux-x86-64.so.2", execute},
		{"/etc/ld.so.cache", readFile},
		{"/dev/urandom", readFile},
	}); err != nil {
		return err
	}
	if err := enforceRuleset(fd); err != nil {
		return err
	}
	return installSocketFilter(false, true)
}
