package confine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestUSBSpikePortSyntax(t *testing.T) {
	for _, port := range []string{"1-1", "2-3.4.1"} {
		if !usbSpikePort.MatchString(port) {
			t.Errorf("rejected USB port %q", port)
		}
	}
	for _, port := range []string{"usb1", "1-0", "1-1:1.0", "1-1,hostbus=2", "../1-1", "01-1"} {
		if usbSpikePort.MatchString(port) {
			t.Errorf("accepted invalid USB port %q", port)
		}
	}
}

func TestUSBSpikeLandlockExactRule(t *testing.T) {
	if dir := os.Getenv("HOMEBOX_USB_RULE_TEST"); dir != "" {
		checkUSBSpikeLandlockRule(t, dir)
		return
	}
	if err := LinuxAvailable(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	for _, file := range []string{"selected", "sibling", "replacement"} {
		if err := os.WriteFile(filepath.Join(dir, file), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestUSBSpikeLandlockExactRule$")
	cmd.Env = append(os.Environ(), "HOMEBOX_USB_RULE_TEST="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func checkUSBSpikeLandlockRule(t *testing.T, dir string) {
	selected := filepath.Join(dir, "selected")
	fd, err := unix.Open(selected, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	rules, err := newRuleset(0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(int(rules))
	if err := addPathRule(rules, fd, readFile|unix.LANDLOCK_ACCESS_FS_WRITE_FILE); err != nil {
		t.Fatal(err)
	}
	// Grant directory mutation only for the fixture. Opens must still use the
	// inode rule, independently of the pathname used for the selected file.
	if err := addFileRule(rules, dir, unix.LANDLOCK_ACCESS_FS_REMOVE_FILE|unix.LANDLOCK_ACCESS_FS_MAKE_REG); err != nil {
		t.Fatal(err)
	}
	if err := enforceRuleset(rules); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"selected", "sibling"} {
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR, 0)
		if file != nil {
			file.Close()
		}
		if name == "selected" && err != nil || name == "sibling" && !errors.Is(err, unix.EACCES) {
			t.Fatalf("open %s: %v", name, err)
		}
	}
	if err := os.Rename(filepath.Join(dir, "replacement"), selected); err != nil {
		t.Fatal(err)
	}
	if file, err := os.OpenFile(selected, os.O_RDWR, 0); !errors.Is(err, unix.EACCES) {
		if file != nil {
			file.Close()
		}
		t.Fatalf("replacement inode reused the grant: %v", err)
	}
}

func TestUSBSpikeQEMUProbe(t *testing.T) {
	library := os.Getenv("HOMEBOX_USB_PROBE_EXEC")
	if library == "" {
		t.Skip("manual QEMU fixture")
	}
	if err := LinuxAvailable(); err != nil {
		t.Fatal(err)
	}
	if err := install(Rules{RuntimeDir: filepath.Dir(library)}, "", true); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	if !strings.HasSuffix(library, "/stock") {
		env = append(env, "LD_PRELOAD="+library)
	}
	t.Fatal(unix.Exec("/usr/bin/qemu-system-x86_64", []string{"qemu-system-x86_64",
		"-machine", "q35", "-nodefaults", "-display", "none", "-device", "qemu-xhci,id=probe",
		"-device", "usb-host,bus=probe.0,hostdevice=/dev/null"}, env))
}
