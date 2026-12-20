# USB passthrough (plan)

Status: planned, not built. The owner asked for a plan on 2026-12-03 (see the
[decision](decisions.md#usb-passthrough)) and approved the
[design document](plan.md) wording below on 2026-12-19. The
[Ubuntu spike](spikes/usb-passthrough.md) passed the physical Samsung device
to one guest with an exact node grant. Guest ADB authorization and the
subsequent phone checks are pending.

## Goal

Develop against a physical USB device from inside a homebox VM, for example:
build an Android app and install it on a phone with `adb`, or flash a custom OS
with `fastboot` or a vendor flashing tool. The VM gets that one device and
nothing else on the host.

## Feasibility by host

| Host | VM layer | Generic USB devices | Verdict |
|---|---|---|---|
| Ubuntu (x86-64) | QEMU/KVM through Lima | QEMU's `usb-host` device hands a host USB device to the guest | Feasible |
| macOS (Apple silicon) | Apple Virtualization framework through Lima `vz` | Only USB mass storage attachments. No generic device passthrough | Not feasible natively |
| Windows | Not built | n/a | Out of scope |

On a Mac host, the alternatives are poor. USB/IP needs a host-side server, and
macOS has no maintained one. Wireless `adb` needs the VM to reach the phone on
the LAN, which the isolation rules forbid. `fastboot` and most vendor flashing
tools are USB-only. Device work therefore happens on a Linux host.

## Design (Ubuntu hosts)

- **Selection by physical port.** Flashing makes a device re-enumerate with a
  different product ID as it moves between normal (`adb`), bootloader
  (`fastboot`), recovery and vendor download modes. Passthrough selects a host
  bus and port. Reattachment is a design goal. Stock QEMU discovery conflicts
  with Homebox seccomp, and an exact Landlock grant applies only to the current
  device inode. The spike resolves the port before launch and passes its node
  explicitly. Live reattachment needs a separate design.
- **Launch path.** Lima has no USB setting. [`homebox-qemu`](../internal/confine/profile_linux.go)
  already rewrites QEMU's arguments (the SLIRP netdev, and Windows firmware and
  TPM), so it adds a `qemu-xhci` controller and the `usb-host` devices. This is
  the same route the [GPU passthrough spike](spikes/gpu-passthrough.md#lima-launch-path)
  proposes for VFIO.
- **Hot plug.** `box usb attach NAME --port B-P` and `box usb detach NAME`
  through QEMU's monitor, plus `box new NAME --usb B-P`, and the same control in
  the desktop app. The attachment is recorded per VM and is never global.
- **Host confinement.** QEMU's Landlock rules gain read and write on the
  attached device nodes under `/dev/bus/usb` only, never the whole tree. Its
  seccomp filter keeps denying `connect(2)`. Detaching revokes access on the
  next launch. A running process keeps the access Landlock already granted, so
  detach also removes the device from QEMU.
- **Host permission.** A udev rule, installed once by
  [`scripts/setup-ubuntu.sh`](../scripts/setup-ubuntu.sh), lets the owner's
  user open USB device nodes without `sudo`. It's limited to an opt-in group,
  or to `uaccess` for the logged-in user.
- **Guest side.** An optional provisioning step installs Android platform tools
  (`adb`, `fastboot`) and the guest udev rules for device access.
- **Status and doctor.** `box status` shows attached ports. `box doctor` checks
  that QEMU's Landlock grant matches the attached devices and nothing more.

## Security

This is a deliberate, opt-in exception to the isolation model, like
[`--nested-virt`](host-setup-linux.md#enable-nested-kvm-for-android):

- The VM fully controls the attached device. That's the purpose, since
  flashing rewrites the device.
- The VM gains a narrow path into the host kernel's USB stack (usbfs) through
  QEMU's requests for that device. A malicious guest could exercise host USB
  driver code. Confinement still limits QEMU to that device.
- No other USB device, host file, LAN address or private range becomes
  reachable.
- Attachments are per VM and per port, off by default, and listed in status.
  They're never saved into images.

## `docs/plan.md` changes (approved by the owner on 2026-12-19)

Requirements table, after the GPU row:

```markdown
| USB device passthrough on a Linux host (flash or debug a physical device, such as an Android phone) | Later, opt-in per VM and per port |
```

Isolation and networking section, as a new bullet:

```markdown
- **USB passthrough (Linux hosts only).** A VM can be given a specific host
  USB port. QEMU's confinement grants only that port's device nodes, and the
  attachment is off by default, per VM, and never saved into images. macOS
  hosts can't offer it: Apple's Virtualization framework has no generic USB
  passthrough.
```

## Plan

1. **Spike** on the Ubuntu host with a Samsung Android phone through
   `homebox-qemu`. Verify ADB authorization, APK install/uninstall, model
   lookup, ordinary reboot, detach, reattach and unplug behavior. Record
   results in the [spike write-up](spikes/usb-passthrough.md).
2. **Approve the `plan.md` wording** above (owner). Done on 2026-12-19.
3. **Build** in about two PRs: first the launch path, confinement, udev rule
   and tests; then the CLI, hot plug, desktop control, doctor and an opt-in
   smoke area using a USB stick, since test runs have no phone.
