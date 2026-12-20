# Setting up an Ubuntu development host

Homebox runs Ubuntu development VMs on x86-64 Ubuntu hosts with KVM and
Landlock ABI 6 or later. The supported stack uses Lima 2.3.0 and QEMU 10.2
with Unix SLIRP forwarding. See [Linux host isolation](../SECURITY.md#the-vm-and-the-linux-host).

## Install host prerequisites

On an x86-64 Ubuntu machine, run this from the checkout as your regular user.
The script calls sudo for system changes and can be rerun.

```sh
./scripts/setup-ubuntu.sh --host-only
```

This installs CA certificates, curl, QEMU and its disk utilities, OVMF
firmware, nftables, the OpenSSH client, and Lima 2.3.0. It also installs
`swtpm`, `swtpm-tools`, and `genisoimage` for the experimental
[Windows guest work](spikes/windows-guests.md). The script checks the Lima
archive's SHA-256, prints package and tool versions, and adds your user to
the `kvm` group.

Enable hardware virtualization in firmware, then sign out and sign back in
to activate group membership. Check the installed binaries and KVM access
from the new session.

```sh
id -nG
limactl --version
qemu-system-x86_64 --version
test -r /dev/kvm && test -w /dev/kvm
```

## Run a VM

After installing Go from the contributor setup below, build and run the CLI.

```sh
go build -o box ./cmd/box
./box host init
./box new main --cpus 2 --memory 4
./box ssh main
./box doctor main
```

Use `box stop`, `box start` and `box rm` to manage the VM. The process
confinement is applied on each start. It uses Landlock and seccomp without
modifying the host firewall. SSH and published TCP ports bind to loopback
unless you enable `box host init --lan`. Install `xdg-open` to open
published URLs from a graphical session. A headless host can use
`box open --print` and `box desktop --no-open`.

### LAN publishing verification

On 2026-11-28, a Mac laptop on the same LAN connected to a 2-CPU, 4-GiB
Ubuntu guest on an Ubuntu 26.04.1 LTS host. These measurements describe
that setup. The laptop was likely using Wi-Fi.

| Check | Result |
|---|---|
| SSH with `HostKeyAlias` and `StrictHostKeyChecking` | 3/3 passed, 0.25–0.44 s including connection setup and a round-trip command |
| Published HTTP | HTTP 200 in 9 ms |
| Ping to the Linux host | 3.0 ms average RTT |
| SSH stream, 200 MB per direction | 56 MB/s download, 41 MB/s upload |

From inside the guest, a public HTTPS request returned HTTP 200 and an
HTTP request to the LAN router was blocked. The guest also passed
`box doctor` with LAN publishing enabled.

## Enable nested KVM for Android

On an x86-64 Linux host, read the nesting setting for your CPU vendor.

```sh
cat /sys/module/kvm_intel/parameters/nested # Intel
cat /sys/module/kvm_amd/parameters/nested   # AMD
```

The loaded module must report `Y` or `1`. With hardware virtualization
enabled, create a VM with `box new NAME --nested-virt`. See the
[Android smoke area](../smoke/android/README.md) for guest KVM permissions,
SDK setup and headless emulator testing.
[Nested KVM changes the VM's risk profile](../SECURITY.md#the-vm-and-the-linux-host).

## Install contributor tools

Run the same script without flags for the full development setup.

```sh
./scripts/setup-ubuntu.sh
```

In addition to the host prerequisites, it installs the Ubuntu build and CLI
packages listed in [the script](../scripts/setup-ubuntu.sh), including Git,
GitHub CLI and ShellCheck. It installs the exact Go version in
[`go.mod`](../go.mod) and verifies the archive's SHA-256. It uses mise for
Node 24 LTS, Python 3.14 and uv, and rustup for stable Rust and Cargo. It
installs Docker Engine, Buildx and Compose from Docker's apt repository,
adds the desktop verifier dependencies below, and enables systemd user
lingering for autostart. The script prints package and tool versions and
checks the Docker daemon with sudo during installation.

Sign out and sign back in to activate the tool paths and membership in
`kvm` and `docker`. Membership in the `docker` group grants root-equivalent
access on the host.

Sign in to GitHub through the browser using HTTPS for Git operations. Set
your own global Git name and email before creating commits.

```sh
gh auth login --hostname github.com --git-protocol https --web
gh auth status
```

Verify the development tools from the new session. Compare `go version`
with `go.mod` and run the Docker smoke check as your regular user.

```sh
go version
node --version
python --version
uv --version
rustc --version
cargo --version
docker --version
docker run --rm hello-world
gh --version
git --version
shellcheck scripts/setup-ubuntu.sh
go vet ./...
go test ./...
```

## Run the smoke tiers

With KVM access, Go, Node.js and ShellCheck available, run
`scripts/test.sh change`, `scripts/test.sh batch`, or `scripts/test.sh full`
from the repository root. The runner uses disposable Linux VM state.
See [Testing](../README.md#testing) for tier selection, evidence and options,
and [the smoke image recipe](../images/homebox-smoke/README.md) for building
the local amd64 image used by the change tier.

Image tests that create state in the system temporary directory still
require 10 GiB of free space on the filesystem holding that state.
If a small `/tmp` causes the free-space check to fail, set `TMPDIR` to a
short writable path on a filesystem with at least 10 GiB available, then
rerun the tests.

The full contributor setup installs Xvfb and D-Bus for the native desktop
verifier and Google's Chrome Debian package for the browser framebuffer
and input smoke. The browser smoke prefers `google-chrome` over Ubuntu's
`chromium-browser` snap launcher and runs with the browser sandbox enabled.
Set `SMOKE_HOST_CHROMIUM` to use another compatible browser executable.

### Diagnose slow VM storage

Check the filesystems and devices behind home and the active Homebox state
directory. Include the swap device when collecting I/O samples during a
slow boot or provision.

```sh
findmnt -T /
findmnt -T "$HOME"
findmnt -T "${HOMEBOX_HOME:-$HOME/.homebox}"
lsblk -o NAME,MODEL,ROTA,TRAN,SIZE,MOUNTPOINTS
iostat -x 5 3
free -g
vmstat 5 3
cat /proc/pressure/io /proc/pressure/memory
```

Compare device latency and queue depth with I/O pressure. Check swap-in
and swap-out rates alongside memory pressure. Swap occupancy alone can
reflect inactive pages left over from an earlier workload. If active
paging coincides with stalls, try a smaller guest or run one VM at a
time. Review swap placement and swappiness if repeated samples still show
contention between swap and the VM disk.

If latency stays high on the state device, compare the same VM workload on
an already mounted, writable NVMe filesystem. Use a separate, short
`HOMEBOX_HOME` path with at least 10 GiB free and keep the original state
for comparison. When staging an image, allow additional space for its
copy and separate time spent copying the disk from guest boot time. The
smoke runner and lifecycle test use disposable state under home, so
setting `HOMEBOX_HOME` externally does not relocate those scratch VMs.

[Lima 2.3.0](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/qemu/qemu.go#L703-L710)
enables discard on the QEMU boot disk and leaves cache and AIO selection to
[QEMU](https://www.qemu.org/docs/master/system/invocation.html). The
defaults are writeback caching and threaded AIO. Check discard activity,
write latency and flush latency during a stall before attributing it to a
disk option.

## Install desktop build dependencies

The full contributor setup includes the GTK4, WebKitGTK 6.0 and X11
development libraries used by the Wails v3 desktop module, plus `xdg-open`
for published server links. Run `./scripts/setup-ubuntu.sh` to install them
on an existing Ubuntu 26.04 setup, then check their versions.

```sh
pkg-config --modversion gtk4 webkitgtk-6.0 x11
```

Build and drive the app from the repository root on the Ubuntu desktop.
The verifier launches the built executable with disposable Homebox, SSH and
XDG state, drives it through AT-SPI and X11, and writes PNG captures to the
evidence directory. D-Bus and Xvfb give the run its own session and display.

```sh
node desktop/scripts/build.js
evidence="$PWD/.smoke-results/desktop-manual"
dbus-run-session -- xvfb-run -a node desktop/scripts/verify-linux.js "$evidence/app"
```

Run the native viewer isolation fixture in its own session and display. It
sets that display's clipboard and uses XTest for a real click.

```sh
dbus-run-session -- xvfb-run -a node desktop/scripts/verify-desktop-isolation-linux.js \
  "$evidence/viewer" --replace-clipboard
```

The fixture uses `xvfb`, `xauth` and `libxtst6` in addition to the desktop
build dependencies.

For VM-backed GUI verification, use a disposable running VM and pass the app
executable and the VM name. The verifier replaces `homebox-linux-fixture.txt`
in the guest's home directory.

```sh
box=desktop/dist/homebox-linux/box
HOMEBOX_HOME=PATH_TO_TEST_STATE "$box" ssh NAME -- 'printf "linux editor fixture\n" > "$HOME/homebox-linux-fixture.txt"'
HOMEBOX_HOME=PATH_TO_TEST_STATE "$box" desktop NAME --install
HOMEBOX_HOME=PATH_TO_TEST_STATE dbus-run-session -- xvfb-run -a node desktop/scripts/verify-linux.js \
  PATH_TO_EVIDENCE desktop/dist/homebox-linux/homebox NAME
```

Set `HOMEBOX_VERIFY_LIFECYCLE=1` to stop and start the disposable VM.
Set `HOMEBOX_VERIFY_CLIPBOARD=1` on the disposable display to check clipboard
transfer in both directions. Use `GDK_DEBUG=no-portals` with
`HOMEBOX_VERIFY_NATIVE_DIALOGS=1` to exercise in-process GTK file choosers
instead of presenting a chooser on the host's live desktop.

For the full GUI lifecycle, start from empty disposable state. The verifier
creates its own short state directory under home, checks host setup and creates
a two-CPU, 4-GiB Ubuntu guest through the app. New VM uses the automatic profile
base image in this verifier. The New VM dialog also supports full provisioning
and compatible saved images. The verifier
checks reprovisioning, stopped-VM resizing and loopback port publishing,
restart, and exact-name deletion. Keep enough disk space for the base build.

```sh
HOMEBOX_FIRST_INDEX=86 dbus-run-session -- xvfb-run -a node desktop/scripts/verify-linux.js \
  PATH_TO_EVIDENCE desktop/dist/homebox-linux/homebox --create-delete
```

Choose an unused index when running alongside other VMs. The full tier runs
this verifier when it selects the desktop area, including for
`scripts/test.sh full --area desktop`.

## Start VMs at host boot

Run as the account that owns the VMs, using a `box` binary at a stable path.

```sh
box autostart on
box autostart status
```

Box enables `~/.config/systemd/user/homebox-autostart.service` under the user
manager's `default.target`. The unit records the selected `HOMEBOX_HOME` and
the absolute tool directories on your current `PATH`. Re-run `box autostart on`
if you move the binary or tools. One state directory can own the job at a time.

The user manager requires lingering to start at boot before login. Full
contributor setup enables it for the setup user. On a host-only installation,
if Box cannot enable it through logind, run the `sudo loginctl enable-linger`
command it prints and re-run `box autostart on`. The user manager starts before
its jobs. The unit orders itself after `network-online.target` in that
manager when a user-level target is available. Ubuntu's system-wide target
belongs to a separate manager. VMs may boot before the host has internet access.

To exercise the installed job in the current session and view its logs:

```sh
systemctl --user start homebox-autostart.service
journalctl --user -u homebox-autostart.service -b
box ls
```

Use `systemctl --user restart homebox-autostart.service` to run an
already-completed job again, or `box autostart run` to restore marked VMs
directly. `box autostart off` disables starts on future boots. It leaves
account-wide lingering settings in place for other services. A reboot with
nobody logged in still needs an owner-attended check.

## Reach the host without a monitor

This is a convenience for the owner as a developer, not part of homebox. Box
doesn't need it, homebox development doesn't need it, and box never sets it up
or reads it. Box only sets up SSH into guests. The owner uses SSH into the
Ubuntu host itself from the laptop so the host stays usable with no monitor,
for example while [GPU passthrough](gpu-passthrough.md) has the display.

The owner uses Tailscale SSH (owner, 2026-12-19), because Tailscale already
runs on the laptop and the host. It was set up on the owner's host the same
day. Coding agents working on homebox may use it for host work (see the
[agent rules](../AGENTS.md#ubuntu-host-access)). On the host, Tailscale runs as a system
service, so it keeps running when the desktop session ends.

1. On the host, check Tailscale is up with `tailscale status`, then turn on
   Tailscale SSH with `sudo tailscale set --ssh`.
2. In the Tailscale admin console, under **Machines**, open the host's menu
   and choose **Disable key expiry**. An expired key while the display is off
   leaves no way in without a monitor.
3. Under **Access controls**, make sure the policy file has an `ssh` rule that
   lets your devices reach your own machines, for example:

   ```json
   "ssh": [
     {
       "action": "accept",
       "src": ["autogroup:member"],
       "dst": ["autogroup:self"],
       "users": ["autogroup:nonroot"]
     }
   ]
   ```

   With `"action": "check"` instead, Tailscale asks you to sign in again in a
   browser every 12 hours by default.
4. On the laptop, run `tailscale status` to find the host's Tailscale name,
   then `ssh USER@NAME`. Optionally add a `Host` alias in `~/.ssh/config`.
5. Confirm a login still works with the host's desktop logged out.

Keep the host's address and name out of this repository. OpenSSH with
key-only logins on the LAN is an optional fallback for when Tailscale is down.
Tailscale SSH only takes port 22 on the Tailscale address, so both can run.
See the [Tailscale SSH docs](https://tailscale.com/docs/features/tailscale-ssh)
and [key expiry](https://tailscale.com/docs/features/access-control/key-expiry).
