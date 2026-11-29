# macOS guests on Lima

The goal is a macOS guest with the same host and LAN isolation as an Ubuntu
guest, usable over pinned SSH and able to run the iOS Simulator. This spike
used an Apple M2 Mac with 32 GiB RAM, macOS 27.2.1 and Lima 2.3.0.

## Installer and first boot

The installed `_images/macos-27.yaml` template selects Apple's macOS 27.2
(`26B123`) arm64 restore image. The CDN reported 25,595,669,503 bytes
(23.84 GiB). The download took 9m 45s. Lima normally stores the download at
`~/Library/Caches/lima/download/by-url-sha256/<URL hash>/data`.
An instance uses `image` and an `image.ipsw` hard link during installation.
Lima removes the instance links after installation. Its cache persists.

Lima prepares the disk when creating the instance. On macOS 26 and later
it defaults to an ASIF disk for this guest. Its VZ installer configuration
attaches the primary disk and a virtual graphics device and has no
network devices. After installation, Lima mounts the guest disk's Data
volume on the host to install a launch daemon and writes root ownership
into the guest's APFS metadata. On boot that daemon runs
`lima-guestagent fake-cloud-init` from a separate read-only configuration
disk. The guest agent enables `sshd`, creates the admin account, and
installs its authorized keys. The default sudo policy is passwordless for
the shutdown command only. The generated GUI password is stored inside
the guest. See [the VZ disk setup](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vz_driver_darwin.go)
and [the macOS guest agent](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/guestagent/fakecloudinit/fakecloudinit_darwin.go).

## Networking and SSH

On normal boot, the VZ driver always creates a user-mode NIC. An empty
`networks` list leaves it attached. `networkOpts.hostLoopback: false`
disables the special route to host loopback services through Lima's
user-mode gateway. It does not disable the NIC or block the rest of
its egress. `vzNAT` is a separate, optional Apple NAT attachment.
A `networks[].socket` entry adds a file-handle NIC using the same
QEMU-style Ethernet framing that homebox already uses. Stock Lima 2.3.0
has no YAML setting to make that socket the only NIC. See
[Lima's VZ network attachment code](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vm_darwin.go)
and [Lima's user-mode networking guide](https://lima-vm.io/docs/config/network/user/).

Lima's default SSH port forwarding for a macOS guest uses its primary
user-mode network. A socket-only guest therefore needs a different inbound
SSH path. The macOS guest also lacks Lima's automatic application port
forwarding. See [Lima's macOS guest guide](https://lima-vm.io/docs/usage/guests/macos/).

The test build kept the stock VZ installer and guest agent. In
`attachNetwork`, it bypassed Lima's normal NIC setup for macOS and
accepted either zero NICs or one `socket` NIC. The latter used Lima's own
`dialQemu` and `newVirtioFileNetworkDeviceConfiguration` path. The test
build kept the virtual graphics device but disabled the host viewer window.
The guest used the macOS 27 image template, no directory mounts, no agent
forwarding, four vCPUs, 8 GiB RAM and a 40 GiB disk. The installer image was
verified against the template SHA-256 and hard-linked from a scratch
download to the instance's `image` path to avoid a duplicate copy.

The installer completed in 3m 48s, and disk patching took about five seconds.
With zero virtual NICs attached, the guest launch daemon started 16 seconds
after VZ reported the VM running. A guest-side probe confirmed macOS 27.2
(`26B123`), no VirtioFS mount, an admin user with authorized keys, and a
local OpenSSH 10.5 response. The guest agent reported a DNS setup error
because it found no Ethernet service. Lima opened its usual host SSH
listener, but the forward had no route to the guest.

The 40 GiB ASIF disk occupied 25.8 GiB on the host after first boot.
The minimum sampled free space during installation was about 63 GiB.

On a second boot, the guest exposed an additional interface for the
socket NIC. The passive socket received no frames with the device left
unconfigured. On the next boot, an in-guest probe matched the interface
to the configured MAC, brought it up with a test-only IPv4 address,
and tried to reach a peer on the same test subnet. The Unix socket
received 14 framed ARP and IPv4 packets. The receiver discarded every frame
and provided no DHCP, gateway or host access. This confirms the guest
can send through Lima's file-handle NIC. Lima's default SSH forward still
targeted the disconnected user-mode network, so `limactl start` timed
out waiting for SSH even though VZ and the guest had started.

## From the spike to the confined profile

The unmodified homebox Seatbelt profile failed a macOS start preflight before
launching a VM. Homebrew's Darwin guest-agent binary was installed, and
Lima reported it missing under confinement. Unlike Lima's Linux plain mode,
macOS still needs that binary. A profile needs a narrowly scoped way for
the confined launcher to read the packaged agent as it builds the
configuration disk.

The [macOS profile](../../README.md#macos-guests-on-apple-silicon) uses stock
Lima and keeps its user-mode NIC for inbound SSH under Seatbelt. The guest
uses the socket NIC for egress. The initial profile used macOS Sequoia
15.6.1 because the installed Xcode 16.2 supported macOS 15.x. The current profile pins
macOS 27.2 for Xcode 27.2. See
[Apple's Xcode system requirements](https://developer.apple.com/xcode/system-requirements/).

- Lima's `hdiutil makehybrid` exited successfully but built an ISO full of
  empty files under the original filesystem policy. A control using a
  13-byte input reproduced the failure. Allowing metadata access to the
  exact APFS Data mount point restored the contents.
- Sequoia declined its DHCP offer because the gateway answered ARP for the
  offered address during macOS duplicate-address detection. Limiting the
  gateway's ARP handling to its own address fixed DHCP.
- A fresh Sequoia guest passed doctor after restarting with its original
  exported SSH pins. Doctor reported 60 passes, zero failures and one skip
  for Lima's local ICMP reply. A separate client identity connected through
  the SSH relay over loopback and verified noninteractive sudo and denial
  of SSH agent forwarding.

## iOS Simulator

An M2 host transferred the local Xcode 16.2 app bundle to the confined
Sequoia guest with tar over pinned SSH. In the guest, `xcodebuild -license
accept` and `xcodebuild -runFirstLaunch` completed noninteractively.
CoreSimulator refused to stage the 8.1 GiB runtime image on the 55 GiB
guest disk. A fresh guest with 4 vCPUs, 8 GiB RAM and an 80 GiB disk
imported the host's iOS 18.3.1 runtime (`22D8075`) using
`simctl runtime add --move`. Both assets were already installed locally,
so staging required no Apple ID sign-in.

The guest compiled a two-label SwiftUI app with the iOS Simulator SDK,
booted an iPhone 16 headlessly with `simctl`, and installed and launched
the app. `simctl bootstatus` finished in 45 seconds. The screenshot taken
with `simctl io booted screenshot` rendered both labels at 1179 × 2556.
The scratch VMs and both restore-image downloads were removed.

The [iOS smoke area](../../smoke/ios/README.md) automates this path with
a headless boot, a SwiftUI appearance log assertion and a screenshot.
On 2026-11-28 it passed with Xcode 16.2 and iOS 18.3.1 on a fresh
macOS 15.6.1 guest. The simulator booted in 68 seconds. Provisioning from
the IPSW took 488 seconds with the initial download and 184 seconds
with the IPSW cached. See the [test history](../test-runs.md).

## Base images

Homebox still installs macOS guests from the IPSW. The Linux restore path
copies a disk and VZ EFI variable store. A macOS VZ guest instead starts with
the Mac hardware model, auxiliary storage and a Mac machine identifier.
Lima 2.3's clone code clears the machine identifier, but copies the guest disk.
The macOS guest agent enables SSH before boot scripts and skips account
creation when the home directory exists. The source SSH host keys can
therefore be available to the listener before a Homebox boot script runs.
The copied home also includes Lima's mode-0400 `password` file, and the
local directory service has a separate password verifier. Removing the
file alone leaves the account password usable. The Linux image scripts
also omit macOS account records and keychains. A saved macOS disk needs
these credentials removed before cloning or a verified way to prevent
them being used until replacement is complete. See
[Lima's clone implementation](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/instance/clone.go)
and its [macOS guest agent](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/guestagent/fakecloudinit/fakecloudinit_darwin.go).

On 2026-11-28, a fresh confined macOS 15.6.1 guest with four vCPUs,
8 GiB RAM and a 40 GiB disk provisioned in 488 seconds including the
IPSW download. Its account had a mode-0400 password file, no history in
the default shell history paths, and no files in its SSH directory other
than authorized keys. A root `sysadminctl -resetPasswordFor` probe fed a
generated password through stdin and observed no change in the local
password verifier digest. The probe reported only whether the digest
changed.

A separate experiment copied the patched installer disk before its first
boot. The clone with regenerated VZ auxiliary storage showed a running VZ
process but had no SSH pins after 90 seconds, when the run was stopped.
With the installer's original auxiliary storage and a new VZ identifier
for each VM, a validation boot and two more boots from the same checkpoint
provisioned in 21.3, 21.6 and 21.5 seconds. Each completed the guest
bootstrap and passed doctor with 60 passes and one skip for Lima's local
ICMP reply. All three boots had different SSH host-key fingerprints,
password file digests, directory-service verifier digests, account GUIDs,
hardware UUIDs and values for ComputerName, LocalHostName and HostName.
Comparisons kept digests in memory and printed only whether they differed.
The known-location credential check found no agent or GitHub CLI login
files, extra SSH keys or non-login user keychains on those boots.

The checkpoint experiment used scratch files. Homebox now stages the
installer disk, hardware model and auxiliary storage together and verifies
a confined clone before publishing the checkpoint. See the [macOS image
recipe](../../images/base-macos/README.md) and
[Lima's Mac platform setup](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vm_darwin_arm64.go).

### Xcode and iOS Simulator in a base

Apple distributes full Xcode through the Mac App Store and as signed
`.xip` archives in Developer Downloads. The App Store requires an Apple
Account to install apps. Developer Downloads works with a free account and
lets the owner pick the version compatible with the guest. A credential-free
HEAD request for the Xcode 16.2 archive redirected to Apple's unauthorized
page. The `xcodes` CLI automates Apple authentication for downloads even when
it uses a separate catalog to discover versions. No supported anonymous
source for a fresh copy of full Xcode was verified. An already downloaded
archive can be reused without signing in again. See
[Apple's Xcode downloads](https://developer.apple.com/xcode/resources/),
[App Store sign-in](https://support.apple.com/guide/app-store/sign-in-fir6253293d/mac)
and [the xcodes download implementation](https://github.com/XcodesOrg/xcodes/blob/main/Sources/XcodesKit/XcodeInstaller.swift).

Cache a versioned, Apple-signed `.xip` under Homebox's local state
(`~/.homebox` by default), acquired by the owner on the host once per
version. The image build consumes the archive and verifies the extracted
bundle. This path can ship a toolchain different from the host's installed
Xcode. Apple documents `xcodebuild -downloadPlatform iOS` as a separate
runtime download and supports exporting and importing that runtime image.
In a signed-out Sequoia 15.6.1 guest, Xcode 16.2's
`xcodebuild -downloadPlatform iOS` downloaded and registered the 8.1 GiB
iOS 18.3.1 runtime (22D8075) in 179.5 seconds. The guest started with zero
registered runtimes, and `simctl runtime list` reported the downloaded
runtime ready. See [Apple's component installation guide](https://developer.apple.com/documentation/xcode/downloading-and-installing-additional-xcode-components).

A boot-once build has to clean up more than the account's home, login
keychain, Lima's password file, SSH host keys and Setup Assistant markers.
It also has to remove the local account record and verifier and account for
system keychains, logs, caches, deleted blocks and APFS snapshots. The
[Linux credential scan](../../images/lib/scan-secrets.sh) checks known paths
and text signatures. A live-file scan alone cannot establish that the
resulting disk contains no recoverable credentials. Removing the only administrator during
a normal boot also leaves the risk of services creating new state before
shutdown. In the boot-once probe, the source account had an APFS crypto-user
record even though it had never signed in to Apple. Root's Directory Service
deletion returned `eDSPermissionError` after the account was removed from
the admin group. The probe stopped before it could pass a credential scan.
No generalized checkpoint was captured, so clone identity and Simulator
readiness for that approach remain unverified.

Offline injection into the OS disk from the host was considered
and rejected because it would involve mounting the guest disk on the host.

For a separate layer, VZ supports read-only disk image attachments. Lima
2.3.0 attaches its per-instance `iso` file as read-only USB mass storage
and uses that mechanism for configuration media as well. Stock Lima's
`additionalDisks` path locks its disk to one instance and attaches it
writable. A toolchain layer should use the former mechanism with media
built from trusted inputs and never written by a guest. See
[Apple's attachment API](https://developer.apple.com/documentation/virtualization/vzdiskimagestoragedeviceattachment/init%28url%3Areadonly%3A%29-9qeco)
and [Lima's VZ attachment code](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vm_darwin.go).

The scratch prototype used a host-built APFS disk image holding only the
existing Xcode 16.2 bundle and signed iOS 18.3.1 runtime image. It cloned an
installer-patched but never booted Sequoia 15.6.1 disk and its auxiliary
storage. Each test VM used four vCPUs, 8 GiB RAM and an 80 GiB disk.
The clone carried Lima's disk-patched marker so normal confined startup
could skip the installer patch, and Lima assigned it a new machine
identifier. The guest detected the APFS disk but needed an explicit
read-only mount from its SSH session. The first clone finished `box new`
in 23.1 seconds and passed doctor with 60 passes and one skip. Two clones
using the same pre-first-boot checkpoint and media generated distinct local
account GUIDs, GUI passwords, directory-service password verifiers,
hardware UUIDs and all three SSH host keys. The configured login name was
the same. The comparison printed only whether values differed.

Xcode ran directly from the read-only volume and completed its first-launch
package setup. CoreSimulator refused to import the runtime directly from
the removable volume because of macOS Privacy & Security. Both `install`
and `ditto` also failed to read the runtime file there. Use the read-only
layer for Xcode and send the cached runtime to the guest over pinned SSH,
then register it with `simctl runtime add --move` from the guest's own disk.
The signed-out download works as a fallback when the local cache is empty.

The timed clone took 301 seconds from `box new` to a completed iPhone 16
Simulator boot. Homebox provisioning took 22.6 seconds. The runtime
transfer took 95.2 seconds and overlapped Xcode setup. Runtime registration
took 29.2 seconds and the `simctl bootstatus -b` command took 79.7 seconds.
The toolchain media and checkpoint were already built. After the boot,
the read-only Xcode compiled the repository's SwiftUI fixture for the
iOS Simulator. The setup avoids repeated IPSW installations and runtime
downloads, while first Simulator use still takes about five minutes on
this test machine.

#### Proposed addition to the design

> **macOS base images.** Capture the installer disk and the VZ hardware
> model and auxiliary storage before first boot. Clone the disk and
> auxiliary storage per VM, generate a fresh VZ machine identifier, and let
> the guest create its account, password and SSH host keys on first boot.
> Box pins the new SSH keys. An optional local iOS development layer comes
> from a versioned, Apple-signed Xcode archive cached on the host. The owner
> acquires the archive and the build receives only the signed payload. Box
> attaches Xcode as read-only virtual media and runs first-launch setup
> inside the VM. Box sends a locally cached, matching Simulator runtime
> over pinned SSH for registration on the guest disk. If the runtime is
> absent from the cache, the guest can download it from Apple while signed
> out. The OS checkpoint and Xcode layer contain no accounts, passwords,
> SSH host keys or tokens.
> VMs retain the same confinement, egress rules and no-host-directory-mount
> configuration as installer-provisioned guests.

## macOS 27.2 verification

On 2026-11-28, the macOS 27.2 restore image (build 26B123) produced an
80 GiB pre-first-boot checkpoint on an Apple silicon Mac running
macOS 27.2.1. Rebuild and validation took 859 seconds including the restore
download. The disposable clone passed 60 doctor checks with the expected
Lima local ICMP skip. The existing bootstrap and confinement scripts
worked with this release.

The Xcode 27.2 archive (build 27B52) passed the code-signature check and
produced read-only APFS media in 166 seconds. With an empty runtime
cache, Xcode downloaded and registered the iOS 27.2 arm64 runtimes from
Apple while signed out. The guest download and registration step took
372 seconds. Xcode 27 exports runtimes as
[`.exportedBundle` directories](https://developer.apple.com/documentation/xcode-release-notes/xcode-26_4-release-notes).

An exported standard iOS 27.2 runtime (build 24B8117) transferred over
pinned SSH and imported in 45 seconds. With the checkpoint, Xcode media
and runtime cached, `box new` took 180 seconds. The iPhone 16 Simulator
finished booting 235 seconds after starting that command, and the
[iOS smoke test](../../smoke/ios/README.md) rendered the SwiftUI fixture.

## Screen Sharing over pinned SSH

A fresh macOS 15.6.1 guest with four vCPUs, 8 GiB RAM and a 45 GiB disk
authenticated browser sessions through Apple's Screen Sharing service. A
prototype copied Apple's launchd job, kept its stock service disabled on
boot, and loaded the copy with `launchctl load -F`. The copy used the same
service label and explicit IPv4 and IPv6 loopback sockets on TCP 5900.
It omitted Bonjour. The guest reported only `127.0.0.1:5900` and
`[::1]:5900` as listeners. After restarting, the stock job was still
disabled and TCP 5900 remained closed until the copy was loaded.

The host reused the desktop proxy's pinned SSH connection, one-time
bootstrap link, cookie and Host/Origin checks. It served noVNC 1.7.0
from the executable and bridged binary WebSocket frames to RFB over SSH.
The prototype used the guest account through Apple's RFB authentication
type 30. It left the legacy shared VNC password option off. Headless
Chromium authenticated, received a 1920 × 1200 canvas, and reconnected
after reload. The framebuffer stayed black in both connections, including
after a separate fixture established a logged-in console session. The
guest's Screen Sharing agent reported `postEventFlag 0 screenCaptureFlag 0`.
Apple's extended session negotiation also authenticated without producing
a visible desktop. Guest doctor reported 60 passes, zero failures and
one skip for Lima's local ICMP reply.

The launchd setup proves the transport and listener confinement. A usable
desktop still requires macOS to grant the Screen Sharing agent capture and
input permissions. Apple's [Screen Sharing instructions](https://support.apple.com/guide/mac-help/mh11848/mac)
enable the service through System Settings, and its
[Remote Management documentation](https://support.apple.com/guide/remote-desktop/apd8b1c65bd/mac)
describes the command-line restrictions. The next spike should establish
a supported permission setup and repeat the pixel, input and reconnect
checks with a loopback-only listener.
