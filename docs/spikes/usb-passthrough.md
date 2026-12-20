# USB passthrough spike on Ubuntu

2026-12-19. The Samsung phone attached to the Ubuntu guest through
`homebox-qemu`. The ADB and lifecycle checks are recorded below.

## Host results

- The x86-64 Ubuntu host runs Lima 2.3.0 and QEMU 10.2.1. The 14 GiB host
  had 8 GiB available before starting the two-CPU, 2 GiB `usb-spike`
  Ubuntu guest from a local base image. The guest booted through the standard
  Homebox QEMU wrapper, gateway and pinned SSH path in a separate state
  directory, with LAN publishing disabled. `box doctor usb-spike` passed
  its baseline confinement and network checks.
- Guest ADB 34.0.5 ran and reported an empty device list. The guest had
  only its emulated USB root hubs. A guest-only udev rule gives the guest
  account access to the Samsung device when it appears.
- The test APK contains only a manifest, with no app code or permissions.
  [AndroidManifest.xml](../../spikes/usb-passthrough/AndroidManifest.xml) is
  its complete source. It was built in the guest with Ubuntu's `aapt` and
  `android-framework-res` packages and signed with `apksigner` using a
  throwaway key. The key was deleted after signing. Signature verification
  passed. The package is `dev.homebox.usbspike`. The APK SHA-256 is
  `ef7b329b9327a3efc0b9654934b4d8c85729ae13bcc09e99eb410e40b2804f96`.
- Under the actual QEMU Landlock and seccomp policy, a fixture with
  `usb-host,hostdevice=/dev/null` failed at libusb initialization with stock
  QEMU. The [spike shim](../../spikes/usb-passthrough/libusb-no-discovery.c)
  disables libusb discovery at initialization. With it the fixture reached
  the explicit device-open stage and rejected the non-USB node. The fixture
  used no physical USB device.
- A subprocess test exercised the Landlock path rule with regular files.
  It allowed read/write access to the selected inode, denied access to a
  sibling, and denied a replacement inode at the same path.

## Physical trial

- The owner connected a Samsung phone in File transfer mode at port
  `1-8`. The existing host ACL gave the owner read/write access to the
  selected node. No host sudo, extra group or udev rule was needed.
- The guest USB inventory showed four emulated root hubs and one Samsung
  device. QEMU held USB file descriptors only for the selected host node.
  The QEMU launch policy denied read and write opens on both a sibling USB
  node on the selected bus and a USB node on the other bus. The test used
  the exact launch policy with the existing confinement probe.
- `box doctor usb-spike` with the phone attached reported 93 passes,
  zero failures and one skip for the built-in virtual gateway ICMP check.
- The phone initially exposed MTP and no ADB interface. Guest
  `adb devices` showed an empty list while waiting for USB debugging.
  Turning debugging on exposed the ADB interface and replaced the host inode.
  The VM could see it after a stop and a fresh port grant.
- The Ubuntu desktop's GVfs MTP mount claimed a phone interface, so guest
  USB configuration failed with error `-32`. Unmounting the phone's MTP
  volume on the host and restarting the VM let QEMU claim the interfaces.
  Guest ADB then reported `unauthorized`, confirming transport to the
  phone. An owner replug also replaced the node. The VM reattached after
  resolving the port again and taking a fresh grant. Confirmation of
  guest ADB authorization and the subsequent phone checks is pending.

## Launch path

Build the test launcher and shim side by side in a private directory. This
uses the Ubuntu host's existing compiler and libusb runtime.

```sh
install -d -m 700 "$USB_SPIKE_BIN"
go build -o "$USB_SPIKE_BIN/box" ./cmd/box
cc -Wall -Wextra -Werror -O2 -shared -fPIC \
  -o "$USB_SPIKE_BIN/usb-spike-libusb.so" \
  spikes/usb-passthrough/libusb-no-discovery.c -l:libusb-1.0.so.0
chmod 600 "$USB_SPIKE_BIN/usb-spike-libusb.so"
```

`HOMEBOX_USB_SPIKE=usb-spike:B-P box start usb-spike` resolves just that
physical port in sysfs before confinement. The prototype requires a Samsung
non-hub device, verifies that its USB character node maps back to the selected
port, and checks read/write permissions. Lima's hostagent needs the exact
grant because QEMU inherits its Landlock policy. The QEMU wrapper rechecks the
recorded device and inode, adds its own matching read/write/ioctl grant and
launches `qemu-xhci` and `usb-host,hostdevice=...`. This gives QEMU an
explicit device node for the selected port and keeps the normal seccomp
filter. The gateway has no USB grant. The prototype has no live attach
command and keeps the selection in the launch policy only.

An exact Landlock grant cannot follow an unplugged device to a new inode.
The shim also disables libusb hotplug discovery. The prototype can attach again
through a full VM stop and start with the same physical port once the new node
exists. The next launch without the opt-in releases the USB access. The
test should distinguish a phone reboot that keeps its node from one that
creates a new node. The latter cannot reattach to the existing QEMU process
with this design.

## Owner and hardware steps

Enable Developer options by tapping Build number seven times, turn on USB
debugging, and plug the phone into the desktop with a data-capable cable.
If prompted for a USB mode, choose File transfer or Charging only. Keep it
in the same physical port. If the Ubuntu desktop mounts the phone as a
volume, eject that volume from the desktop before attaching the device to
QEMU. When guest ADB connects, unlock the phone and
accept **Allow USB debugging?**. **Always allow from this computer** keeps
that guest key authorized for the reboot trial.

The runner can identify the USB port without reading serial attributes.
For example, this command prints the port for each connected Samsung USB
device. Use the port that appeared when the phone was plugged in.

```bash
for dev in /sys/bus/usb/devices/*; do
  if [[ -r "$dev/idVendor" ]] && [[ $(<"$dev/idVendor") == 04e8 ]]; then
    basename "$dev"
  fi
done
```

If the owner's account already has read/write access to the selected node,
skip the host rule. Otherwise, the owner can run the following in Bash with
`usb_port` set to the discovered bus-port value, as their usual Ubuntu user.
It installs a rule scoped to that physical port and Samsung vendor, reloads
rules, and applies the rule to the selected device. It uses owner-only mode
and does not change groups or install packages.

```bash
rule=$(mktemp)
printf 'SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", KERNEL=="%s", ATTR{idVendor}=="04e8", OWNER:="%s", MODE:="0600"\n' \
  "$usb_port" "$(id -u)" > "$rule"
sudo install -m 0644 "$rule" /etc/udev/rules.d/99-homebox-usb-spike.rules &&
  sudo udevadm control --reload-rules &&
  sudo udevadm trigger --action=add "/sys/bus/usb/devices/$usb_port"
rm -f "$rule"
```

After the trial and VM stop, the owner can remove the temporary rule and
reload udev. Unplug the phone to remove the currently granted device node.

```sh
sudo rm /etc/udev/rules.d/99-homebox-usb-spike.rules
sudo udevadm control --reload-rules
```

In the attached guest, confirm that the only added USB device is the phone
and that `adb devices` shows one authorized device. Install the signed APK
with `adb -d install ~/usb-spike-apk/usb-spike.apk`, uninstall it with
`adb -d uninstall dev.homebox.usbspike`, and run
`adb -d shell getprop ro.product.model`. Then run plain `adb -d reboot`
and check the host node and guest list after the phone finishes booting.
Check detach by stopping and starting the guest without the opt-in. Check
reattach by starting again with the selected port. Unplug during an
attached session and check that ADB loses the device and that Homebox can
still reach the guest. Record whether replugging needs a new VM launch.
Keep phone identifiers and ADB keys out of evidence. No flashing or
alternate boot modes are part of this trial.

## Build implications

First finish the physical trial and record the initial attach, authorization,
install/uninstall, model, ordinary reboot, detach, reattach and unplug
results. Verify there is no grant for sibling usbfs nodes. For the build,
choose either restart-based reattachment with a fresh exact policy or a
narrow device broker that can safely hand off a new handle keyed to the port
while QEMU is running. A live approach also needs a QEMU/libusb integration
that supports explicit handles without broad USB enumeration or netlink
access. The source-level constraint applies even if the handset keeps its
node during an ordinary reboot. If the launch-only scope changes the agreed
design, bring the wording back to the owner.
