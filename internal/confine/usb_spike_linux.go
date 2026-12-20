package confine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

var usbSpikePort = regexp.MustCompile(`^[1-9][0-9]{0,2}-[1-9][0-9]{0,2}(\.[1-9][0-9]{0,2}){0,6}$`)

// SelectUSBSpikeDevice resolves a physical port before starting the confined
// hostagent. Only the Samsung device on that port is eligible for this spike.
func SelectUSBSpikeDevice(rules *Rules, port string) error {
	if !usbSpikePort.MatchString(port) {
		return fmt.Errorf("invalid USB port (expected bus-port[.port])")
	}
	sys := filepath.Join("/sys/bus/usb/devices", port)
	real, err := filepath.EvalSymlinks(sys)
	if err != nil {
		return fmt.Errorf("resolve selected USB port: %w", err)
	}
	vendor, err := os.ReadFile(filepath.Join(real, "idVendor"))
	if err != nil || strings.TrimSpace(string(vendor)) != "04e8" {
		return fmt.Errorf("selected USB port must contain a Samsung device")
	}
	class, err := os.ReadFile(filepath.Join(real, "bDeviceClass"))
	if err != nil || strings.TrimSpace(string(class)) == "09" {
		return fmt.Errorf("selected USB port must contain a non-hub device")
	}
	bus, _, _ := strings.Cut(port, "-")
	busNum, _ := strconv.Atoi(bus)
	addr, err := os.ReadFile(filepath.Join(real, "devnum"))
	if err != nil {
		return fmt.Errorf("read selected USB address: %w", err)
	}
	devNum, err := strconv.Atoi(strings.TrimSpace(string(addr)))
	if err != nil || devNum < 1 || devNum > 127 {
		return fmt.Errorf("invalid USB device address")
	}
	node := fmt.Sprintf("/dev/bus/usb/%03d/%03d", busNum, devNum)
	fd, err := unix.Open(node, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open selected USB node: %w", err)
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	minor := uint32((busNum-1)*128 + devNum - 1)
	actual, err := filepath.EvalSymlinks(fmt.Sprintf("/sys/dev/char/189:%d", minor))
	if err != nil || actual != real || st.Mode&unix.S_IFMT != unix.S_IFCHR ||
		st.Rdev != unix.Mkdev(189, minor) {
		return fmt.Errorf("selected USB port changed during resolution")
	}
	if err := unix.Access(node, unix.R_OK|unix.W_OK); err != nil {
		return fmt.Errorf("selected USB node needs host read/write access: %w", err)
	}
	launcher, err := filepath.EvalSymlinks(rules.Launcher)
	if err != nil {
		return err
	}
	library := filepath.Join(filepath.Dir(launcher), "usb-spike-libusb.so")
	rules.USBSpike = &usbSpikeDevice{Node: node, Library: library, Device: st.Dev, Inode: st.Ino, Rdev: st.Rdev}
	return nil
}

func (device usbSpikeDevice) addRules(ruleset uintptr) error {
	fd, err := unix.Open(device.Node, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open selected USB node for Landlock: %w", err)
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFCHR || unix.Major(st.Rdev) != 189 ||
		st.Dev != device.Device || st.Ino != device.Inode || st.Rdev != device.Rdev {
		return fmt.Errorf("selected USB node changed before confinement")
	}
	rights := uint64(readFile | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV)
	if err := addPathRule(ruleset, fd, rights); err != nil {
		return fmt.Errorf("grant selected USB node: %w", err)
	}
	if err := addVerifiedRule(ruleset, device.Library, readFile, unix.S_IFREG); err != nil {
		return fmt.Errorf("grant private USB spike library: %w", err)
	}
	return nil
}
