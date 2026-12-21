# homebox

An exe.dev-style development VM on your own hardware. Run homebox on a Mac or a supported Linux host,
then SSH from your laptop straight into an isolated VM. In the Ubuntu guest you can
run coding agents such as Claude Code and Codex with full permissions, run any
server, and render and screenshot UI.

- **Hosts.** Apple silicon macOS (Lima/VZ) and supported x86-64 Ubuntu Linux
  (Lima/QEMU/KVM), with a CLI and Wails desktop app on both.
- **Guests.** Ubuntu development VMs on both hosts, and macOS 27 guests on
  Apple silicon for Mac and iOS development.
- **Access.** Pinned SSH and opt-in LAN publishing, with status, live logs,
  a terminal, SFTP and an optional Ubuntu remote desktop.
- **Repeatable development.** Local Ubuntu base and saved images, an optional
  guest agent factory, and opt-in nested KVM for Android emulator work.

Windows host support is planned.

## Quick start (on the Mac that hosts the VMs)

```sh
brew install lima go
go build -o box ./cmd/box            # or: go install ./cmd/box

# Once: add the generated local SSH aliases to the top of ~/.ssh/config.
./box host init --ssh-include

# Create a VM. The first build downloads the image and provisions the profile.
./box new main

ssh main
./box open main                      # open guest port 8000 in the Mac's browser
```

Use `main` with `scp`, `rsync`, or Remote-SSH in VS Code or Cursor. The local
alias uses the VM driver's existing identity. To add the Include yourself,
run `box ssh-config --include` and put its output at the top of
`~/.ssh/config`. The opt-in installer saves a copy of an existing config
before editing it.

### macOS guests on Apple silicon

With Lima 2.3.0 and its packaged Darwin guest agent installed, create a
macOS 27.2 guest and connect over pinned SSH:

```sh
./box new mac --profile macos
./box ssh mac
./box doctor mac
```

Build a local installer checkpoint with `box image rebuild --profile macos`.
Later macOS guests clone it when the profile and requested disk size match.
Without a matching checkpoint, or with `--force-provision`, creation uses
Apple's roughly 24 GiB restore image. The Mac host must run the guest OS
version or a newer one. Start, stop and remove macOS guests through `box`.
The profile provides a macOS admin environment with noninteractive sudo.
The Ubuntu tooling,
saved-image workflows and `box desktop --install` are Ubuntu features.
See the [macOS guest security model](SECURITY.md#macos-guest-profile).

For iOS development, add signed Xcode and the Simulator runtime on first
provisioning. This opt-in accepts the Xcode license inside the guest.

```sh
box image rebuild --profile macos --disk 80
box new ios --profile macos --disk 80 --xcode 27.2
box ssh ios -- 'DEVELOPER_DIR=/Volumes/HomeboxXcode/Xcode.app/Contents/Developer xcrun simctl list runtimes'
```

Box reuses the local media or builds it from the archive at
`~/.homebox/cache/xcode/27.2/Xcode.xip`. Use `--xcode-source` to supply a
different archive path. An installed `.app` such as
`/Applications/Xcode.app` also works as a stopgap. Put a matching runtime export at
`~/.homebox/cache/xcode/27.2/iOS.exportedBundle` to transfer it over pinned
SSH. Older Xcode exports can use `iOS.dmg` in the same directory.
Without a cached runtime, the guest downloads it while signed out. Set
`HOMEBOX_HOME` to use a different state directory. See the
[iOS Simulator smoke test](smoke/ios/README.md).

## Quick start on Ubuntu Linux

Use an x86-64 Ubuntu host with KVM access, Landlock ABI 6 or later,
Lima 2.3.0, QEMU 10.2, OVMF, OpenSSH and iproute2. Install the distro
QEMU and OVMF packages so QEMU and qemu-img are in `/usr/bin`. The
[Ubuntu host setup](docs/host-setup-linux.md) has the installation script.
`box host init` checks host prerequisites. For KVM permission errors,
check membership in the `kvm` group and start a new login session after
changing it.

```sh
go build -o box ./cmd/box
./box host init
./box new main --cpus 2 --memory 4
./box ssh main
./box doctor main
```

SSH and published TCP ports bind to loopback by default. For laptop access,
use the LAN setup below. Use `box open --print main` to print a service URL
in a session without a browser. Start and stop through `box` so each boot
loads the Linux confinement policy. Save and restore use standalone QEMU disks on Linux.

### Windows guests on Ubuntu

Windows guests require an x86-64 Ubuntu host with KVM, OVMF and swtpm.
The `windows` profile uses the Windows Server 2025 Desktop Experience
evaluation. For Windows 11 Pro, download the English (United States)
x64 26H2 ISO from the [Microsoft download page](https://www.microsoft.com/en-us/software-download/windows11)
and place it at `~/.homebox/iso/Win11_26H2_English_x64.iso`. Box checks
the ISO against the profile's pinned SHA-256.

```sh
box new win --profile windows-11 --cpus 2 --memory 4 --disk 64
box ssh win
box doctor win
box desktop win
```

The installer uses an isolated local account. The first boot can take
several minutes. The profile does not support saved images or nested
virtualization. On first boot the guest installs TightVNC for
`box desktop` and the desktop app's Desktop tab. If the initial download
fails, run `box desktop win --install` to retry. To set a password for
Windows desktop sign-in, open an interactive `box ssh win` session and
run `Set-LocalUser -Name homebox -Password (Read-Host -AsSecureString)`.

Run the Windows 11 smoke with
`SMOKE_WINDOWS=1 SMOKE_WINDOWS_PROFILE=windows-11 scripts/test.sh full --area windows`.
Leave `SMOKE_WINDOWS_PROFILE` unset to test Server 2025. See the
[Windows guest spike](docs/spikes/windows-guests.md) for sources and
measurements.

## SSH from a laptop

On the VM host, authorize the laptop's public key and enable LAN publishing.
Restart an already running VM so it picks up those settings. Run
`box start NAME` for each older box that still needs its host keys pinned.

```sh
./box host init --lan --authorized-key ~/laptop_id_ed25519.pub
./box stop main
./box start main

./box ssh-config --installer > homebox-ssh.sh
```

Use `--host ADDR` if the default hostname is unreachable from the laptop; on
Ubuntu, pass the host's LAN name or IPv4 address. Exports use
`AddressFamily inet` because the published SSH relay listens on IPv4. If the
laptop cannot resolve the LAN name to IPv4, export again with the host's LAN
IPv4 address. Transfer `homebox-ssh.sh` to the
laptop over a trusted channel such as AirDrop or USB, then run:

```sh
sh homebox-ssh.sh
ssh main
```

If the Mac has Remote Login enabled, you can generate and run the installer
in one step from the laptop. Replace the destination and binary path with
yours. This trusts the Mac's own SSH host key, which you should verify before
using the pipeline.

```sh
ssh user@mac.local '/absolute/path/to/box ssh-config --installer' | sh
```

The installer saves the aliases and pins under `~/.ssh` and prepends an
Include to `~/.ssh/config`, backing up the existing config before changing
it. OpenSSH checks the exported keys from the first VM connection. Generate
and run the installer again after adding or recreating a VM.

### After an intentional guest host-key change

If start or provision reports changed SSH keys, leave the VM running and
run `box repin NAME` on the VM host. Review the old and new SHA-256 fingerprints
and confirm only if you intended the change. Use `box repin NAME --yes` for
an intentional change in a non-interactive session. Box refreshes the host's
aliases, and you need to generate and run the laptop installer again.

The command reads new keys over the driver's authenticated connection. If
you also replaced Lima's own pinned guest key, restore that key before
running `box repin` so the driver can authenticate the guest.

## Commands

| Command | Does |
|---|---|
| `box host init [--lan/--no-lan] [--authorized-key FILE] [--ssh-include]` | Checks Lima, sets LAN publishing, adds laptop keys or installs the local SSH Include |
| `box new NAME [--profile ubuntu\|macos] [--cpus 4] [--memory 8] [--disk 50] [--force-provision] [--nested-virt] [--xcode VERSION] [--xcode-source PATH]` | Creates and starts a VM, using the profile base image when supported |
| `box new NAME --image IMAGE [--cpus N] [--memory GiB] [--disk GiB]` | Creates a VM from a saved disk with fresh identity and ports |
| `box image rebuild [--profile P] [--disk GiB]` | Rebuilds the Ubuntu profile base or the macOS installer checkpoint locally |
| `box image save NAME IMAGE` | Saves a stopped VM's disk as a local image |
| `box image ls` / `box image rm IMAGE` | Lists or removes local images |
| `box image copy IMAGE --from-home DIR` | Copies a saved image from a trusted local state directory |
| `box image export IMAGE FILE` / `box image import FILE [--name NAME]` | Writes or verifies and loads a compressed image archive |
| `box ls [--json]` | Lists VMs, published ports, last doctor health and host-side resource use |
| `box status NAME [--json]` | Shows VM health, usage, listeners, containers, coding agents and recent egress denials |
| `box top [NAME] [--json]` | Refreshes resource use for running VMs every two seconds. Redirected output and `--json` use JSON Lines |
| `box autostart on\|off\|status\|run` | Configure the boot job, inspect its installation, or start marked VMs now |
| `box start` / `stop` / `rm [-f]` NAME | Lifecycle |
| `box resize NAME [--cpus N] [--memory GiB] [--disk GiB]` | Shows the current size or resizes a stopped VM. The disk can only grow |
| `box ssh NAME [-- cmd...]` | A shell or a command in the VM |
| `box ports NAME [--add G:H] [--rm G] [--set G:H]` | Shows or changes published ports (VM stopped) |
| `box provision NAME` | Re-runs provisioning (idempotent) |
| `box logs NAME [-f] [--source S] [--unit U] [-n N] [--json]` | Prints recent logs or follows new entries |
| `box ssh-config [--host ADDR] [--installer \| --known-hosts \| --include]` | Prints laptop SSH aliases, their installer or pinned keys, or the local Include line |
| `box repin NAME [--yes]` | Reviews and replaces pins after an intentional guest host-key change |
| `box open NAME [GUEST_PORT] [--print]` | Opens the published URL on macOS or Linux, or prints it. The guest port defaults to 8000 |
| `box desktop NAME [--install \| --no-open]` | Installs the optional Ubuntu desktop or opens it over pinned SSH |
| `box doctor [NAME]` | Checks guest networking, host sandbox isolation and SSH listener ownership, then saves the result for `box status` and `box ls` |

Each VM gets an index `n`: SSH on host port `2200+n`, and guest ports
`8000–8099` on host ports `10000+100n …`. So for the first VM, a dev server on
guest port 8000 is `http://<mac>:10100` from the laptop.

For example, run `box status main` to see which guest listeners have a
published URL, or `box top main` to watch CPU, memory, load and disk usage.
On macOS, host CPU and physical memory footprint come from the Virtualization process.
`box status` also shows Lima's hostagent separately. If box cannot identify
the VM process, it labels the hostagent-only measurements. Guest resource
readings come from SSH.

## Saved VM images

On supported macOS and Linux hosts, `box new` builds a signed-out Ubuntu base
image on first use. Later VMs boot a copy and update the installed packages
and coding agents. Run `box image rebuild` to refresh the cache on demand,
or use `box new NAME --force-provision` to bypass the cache and run full
provisioning from the cloud image.

To save your own VM, stop it and save its disk:

```sh
box stop main
box image save main dev-tools
box new work --image dev-tools
box doctor work
```

The new VM runs with its own SSH pins and port allocation. It defaults to the
image's disk size and accepts a larger `--disk`. CPU and memory follow the normal
`box new` defaults. Save and export warn because images carry everything on
the guest disk, including any agent logins and tokens.

To move an image to a host with the same backend and guest architecture, run `box image export dev-tools dev-tools.hbimg.gz`,
copy the archive by hand, then run `box image import dev-tools.hbimg.gz` there.
Import verifies the disk's SHA-256 and preserves the original image name.
See [image storage and compatibility](docs/images-and-sleep.md#images).

### Host storage headroom

Keep at least 10 GiB available on the volume that holds homebox state.
`box new`, starting a stopped VM, and `box image save`, `import` and `copy`
check this before admitting the operation. `box doctor` and `box status NAME`
report available space on that volume. For status JSON, see `host_free_bytes`.
See [aggregate storage limits](SECURITY.md#not-covered) for what can still grow.

## Remote desktop

On the VM host, install Xfce and KasmVNC in a running Ubuntu box:

```sh
box desktop main --install
box desktop main
```

The installer also works on existing boxes. The second command starts Xfce
on demand and opens the browser on macOS or Linux. Use `--no-open` to print the
one-time URL and open it in a browser on the same machine within one minute.
Keep the command running while you use the viewer. Ctrl-C closes the
tunnel. You can run the command again to return to the same Xfce session
until the guest or its desktop service stops. Guest TCP port 8444 is
reserved for the SSH tunnel. Remove any existing published mapping for
that guest port before installing.

## Logs

```sh
box logs main
box logs main --source provision -n 20
box logs main -f --source guest --unit docker.service --json
```

The sources are `provision`, `host`, `net`, and `guest`. A snapshot prints
the latest 100 lines per source by default, ordered by time. Use `-f` to
keep receiving new lines and Ctrl-C to exit. `--unit` filters the guest
journal by systemd system unit. Plain output labels guest messages with their
unit or syslog identifier. `--json` emits one JSON object per line, with
`identifier` when the guest supplies one.

Host-side logs remain available when a VM is stopped. Box keeps the last five
provisioning logs and displays the latest one. Run `box provision NAME` on
existing Ubuntu VMs to enable guest journal access.

## What's in the VM

Ubuntu 26.04 LTS with build tools, Docker (with Compose and Buildx), Node,
Python and uv via mise, Claude Code, Codex, Playwright with Chromium, Xvfb
for headed apps, and Tailscale (installed, off). Log the agents in yourself;
for full permissions use `claude --dangerously-skip-permissions` or
`codex --dangerously-bypass-approvals-and-sandbox`.

Ubuntu provisioning allows unprivileged user namespaces for the Chromium
and Electron process sandboxes. Playwright callers can enable Chromium's
sandbox with `chromiumSandbox: true`. To apply the guest setting to an existing
VM such as `dev`, run `box provision NAME` or select **Re-run provisioning**
in the app. See [the guest security model](SECURITY.md#browser-processes-inside-the-ubuntu-guest).

### Optional Android emulator and agent factory

On supported x86-64 Linux QEMU/KVM hosts, create an Ubuntu VM with
`box new NAME --nested-virt` to expose hardware virtualization. The
[Android smoke guide](smoke/android/README.md) covers the headless AOSP emulator.

The optional [agent factory](factory/README.md) uses `node run.js` inside the
guest to run bounded Codex turns and publish changes after project health checks.

## Stopping and starting

`box stop NAME` shuts the VM down cleanly; `box start NAME` boots it again
from the same disk, with no re-provisioning. Only `box rm` deletes a VM's disk.

Once stopped, use `box resize NAME` with the sizes you want to change. CPU and
memory changes follow the same host limits as `box new`. The root filesystem
grows at the next boot after a disk increase. If a resize is interrupted,
run `box resize NAME` without flags to reconcile and display the recorded size.

- **Kept:** files and git checkouts, installed packages and tools, agent
  logins, shell history, Docker images and volumes, the VM's ports and SSH
  aliases.
- **Lost:** running processes (dev servers, agent sessions, tmux, background
  jobs), and anything only in memory or `/tmp`.
- **Back on their own:** sshd and Docker start at boot, and so do containers
  with a restart policy (`--restart unless-stopped`, or `restart:` in Compose).
  To bring back your own server, run it as a systemd service or in such a
  container.

Enable `box autostart on` to start marked VMs after the host boots.
`box new NAME` and `box start NAME` mark a VM, and `box stop NAME` clears
its mark. Existing records start unmarked. Run `box autostart status`
to check the installation or `box autostart off` to disable future runs.
See [Ubuntu setup](docs/host-setup-linux.md#start-vms-at-host-boot)
and [macOS setup](docs/host-setup-macos.md#start-vms-at-host-boot) for
installation and logs.

If the network daemon stops while a VM is running, `box status` and
`box doctor` report the failure. Save any work you can still access, then run
`box stop NAME` followed by `box start NAME` to restore networking.

## Isolation

The VM has no mounts, and its sshd refuses SSH agent and X11 forwarding.
Lima's built-in NIC carries inbound SSH and published HTTP ports.
On macOS the VM helper runs under Seatbelt. On Linux QEMU's built-in network
uses restricted SLIRP and its helper processes use Landlock and seccomp. A second NIC sends IPv4 traffic over a Unix
socket to box's per-VM gateway, which checks every new destination before
opening a host socket.

The gateway allows public IPv4 TCP, UDP and ICMP echo, including DNS directly
to public resolvers. It blocks host and private network destinations even
when root in the guest changes its routes. Run `box doctor` to check.

See [SECURITY.md](SECURITY.md) for the full security model, and the
[architecture](docs/architecture.md) for known limitations.

## Desktop app

For a local VM, use **Settings** to manage published ports, resize a
stopped VM, review changed SSH host keys, or copy the laptop SSH setup.
**About homebox** in the app menu shows the app and bundled `box` versions.
See [Desktop and CLI parity](docs/desktop-parity.md).

Build from the repository root with Go 1.27.4 and Node.js 22 (22.12 or
later), 24, or 26+. On macOS, install Xcode Command Line Tools and put Lima
in a standard Homebrew location (`/opt/homebrew/bin` or `/usr/local/bin`).

```sh
node desktop/scripts/build.js
open desktop/dist/homebox.app
```

On Ubuntu 26.04, install the [desktop build dependencies](docs/host-setup-linux.md#install-desktop-build-dependencies).
Build and run the application from a graphical session.

```sh
node desktop/scripts/build.js
desktop/dist/homebox-linux/homebox
```

Keep `homebox` and its bundled `box` together. To add a launcher, install the
generated entry into the current user's application menu.

```sh
install -Dm644 desktop/dist/homebox-linux/homebox.desktop "${XDG_DATA_HOME:-$HOME/.local/share}/applications/homebox.desktop"
```

The launcher points to this build directory. Reinstall the entry after
moving the build. Local Linux VMs require [Linux host support](docs/host-setup-linux.md).

Choose **Set up this Mac** or **Set up this host** when prompted, then
**New VM**.
The form starts with the same profile and sizes as `box new`. Choose the profile
default, **Provision from scratch**, or a compatible local saved image. A saved
image supplies the profile and minimum disk size and copies any credentials on
its disk. On Linux hosts with nested KVM, **Enable nested virtualization** is
available for Ubuntu guests. The operation panel shows provisioning steps and
logs while you browse other VMs.
The app lists local VMs, including stopped ones, and shows their status,
resources, listening servers, network denials and live logs. Start, stop and
run doctor from the window. Use **More** on a local VM to re-run provisioning
or permanently delete the VM and its disks by typing its name.
**Open terminal** starts a pinned SSH session. The session tabs share a
connection and run separate shells. For remote VMs, the app offers SSH agent
keys first, then tries unencrypted default SSH keys. **Files** browses the
selected VM over SFTP, starting in the SSH user's home directory. Upload and
download use native file dialogs. The file list shows control and format
characters as Unicode codes. Use real paths when opening files. Open UTF-8
text files up to 2 MiB for light
editing, use ⌘S and ⌘F on macOS or Ctrl+S and Ctrl+F on Linux to save
and find, and use **Reload and compare** if
the VM file changed since you opened it. Open **Desktop** and choose
**Connect** to use Xfce in the app. If the layer is missing, choose
**Install desktop** on a running Ubuntu VM. Leaving the tab or switching
VMs closes the tunnel. Reconnecting returns to the same Xfce session.
Use **Paste to VM** and **Copy from VM** in the connected Desktop toolbar
to transfer plain text, up to 1 MiB per click. After **Paste to VM**,
paste from the clipboard in the guest app. Run `box desktop NAME --install`
to add clipboard support to an existing desktop layer. Use **Files** to
move files between your computer and the VM.

The bundle embeds the frontend and includes the matching `box` executable for
the network daemon.
Other hosts lists VMs from the laptop SSH installer. Use **Add a host** for
another SSH alias pinned in `~/.ssh/homebox_known_hosts`. Reachable VMs show
live guest readings. A changed or missing pin blocks the connection. After an
intentional rebuild, review and replace the host keys in **Settings** on the
VM's host or run `box repin NAME` there. Then reinstall the
laptop SSH config. For a published Windows guest, select its imported alias
under **Other hosts**, then choose **Desktop → Connect**. The app reaches
TightVNC through the guest's pinned SSH connection.

See the [spike report](docs/spikes/wails-desktop.md) for the build background and
[SECURITY.md](SECURITY.md#linux-guest-viewer) for Linux viewer isolation and limits.

## Testing

Run the tiers locally on a supported macOS or Ubuntu host with Lima, Go,
Node.js and ShellCheck installed. Run desktop development and regression
checks on the Ubuntu desktop with the
[disposable Xvfb setup](docs/host-setup-linux.md#install-desktop-build-dependencies).
On macOS, the runner reports `SKIP` when it automatically selects the desktop
area. An explicit `--area desktop` still runs the macOS desktop checks. That run
requires the Xcode command line tools and a signed-in session with Accessibility
and Screen Recording permissions. Close any running copy of the checkout's
desktop build first and keep the verifier window in front while it sends input.

- **Change**, before merging, targets ten minutes. Runs gofmt, Go vet and
  unit tests, test runner checks, offline agent factory tests, relative Markdown
  link checks, and ShellCheck. It selects smoke areas from changes since the
  merge base with `origin/main`, including staged, unstaged and untracked
  files. Guest changes select OS checks and two checks for provisioned
  runtimes. CLI and core changes select `box doctor`. Desktop changes build
  the app and run platform-native verifiers when their prerequisites are available.
- **Batch**, every few merges, adds the real-VM Go tests, `box doctor` and every
  smoke area at quick level on a freshly provisioned guest. Targets 30–60
  minutes. The VM lifecycle test requires UDP DNS replies from at least two
  independent public resolvers inside a Docker container.
- **Full**, run occasionally, includes every smoke area at full level, the
  remote desktop host checks, and native verification of Files, Settings,
  the Desktop tab and viewer isolation. News Digest
  runs when `SMOKE_NEWSDIGEST_REPO` points to a checkout. The Android smoke
  requires a nested-KVM Linux host and `SMOKE_ANDROID=1`.

Run the same tiers on a supported x86-64 Linux host with KVM and Lima 2.3.0.
Run the [full Ubuntu contributor setup](docs/host-setup-linux.md#install-contributor-tools)
for the test dependencies, including the native desktop verifiers' disposable
X11 display and the host browser. Use an amd64 QEMU smoke image for saved-image runs.

```sh
scripts/test.sh change
scripts/test.sh change --base HEAD~1
scripts/test.sh batch --area os
scripts/test.sh change --area desktop  # Ubuntu
scripts/test.sh full --area desktop    # Ubuntu
SMOKE_IOS=1 scripts/test.sh change --area ios
scripts/test.sh full --area containers --match distroless
scripts/test.sh full --area gui --match 'GTK|Qt'
scripts/test.sh full --keep-vm
scripts/test.sh last
scripts/test.sh bisect GOOD BAD batch --area os
```

`--area` is repeatable and overrides automatic selection. Use a smoke area
name, `doctor`, `e2e` or `desktop`. Static checks run at every tier.
`--match` applies a case-insensitive regular expression to smoke labels.
`--keep-vm` prints the scratch state location and removal command. Pick an
unused index with `HOMEBOX_TEST_INDEX` (default 70) when running alongside
other VMs or test runners. Set `HOMEBOX_TEST_VM_NAME` to name the runner's
shared smoke VM (default `settingsvm`). The News Digest area runs when selected and
`SMOKE_NEWSDIGEST_REPO` points to a checkout.
The iOS area runs by itself on a fresh macOS guest and requires
`SMOKE_IOS=1` and compatible host assets.

The change tier uses `homebox-smoke` from `~/.homebox` when VM checks are
selected and guest profile files are unchanged. The runner clones the image
into isolated state and uses the store's recorded
disk digest. If cloning is unavailable, it warns and copies the disk.
Explicit archives are checked against their recorded digest during import.
Use a dedicated test image without signed-in accounts. See
[the build and import instructions](images/homebox-smoke/README.md).

Measured with `scripts/test.sh change --area os --area runtimes --area doctor`
from the default store on a Mac14,10. See the [run history](docs/test-runs.md).

| Staging method | Image staging | Total |
| --- | ---: | ---: |
| APFS clone | <0.1 s | 198.4 s |
| Previous gzip export and import | 483.0 s | 685.4 s |

| Set with | CLI equivalent | Purpose |
| --- | --- | --- |
| `HOMEBOX_SMOKE_IMAGE` | `--image NAME` | Choose the saved or imported image name. Default: `homebox-smoke`. |
| `HOMEBOX_SMOKE_IMAGE_HOME` | `--image-home DIR` | Choose a saved-image state directory. Default: `~/.homebox`. |
| `HOMEBOX_SMOKE_IMAGE_FILE` | `--image-file FILE` | Import an archive directly into isolated state under the chosen image name. Takes precedence over the store. |

Flags take precedence over their corresponding variables. Set
`HOMEBOX_SMOKE_IMAGE_HOME` if you previously used `HOMEBOX_HOME` to select
the source store. If the selected image is unavailable, the runner warns
and provisions a fresh VM for the change tier. Guest-profile changes use
fresh VMs in that tier. Batch and full default to fresh VMs. To test a
specific restored image with either tier, pass an image flag, such as
`scripts/test.sh full --image homebox-smoke`. These runs fail if the
image cannot be staged. GitHub CI remains informative.

Logs live in `.smoke-results/` by default. Set `SMOKE_RESULTS` to choose a
different directory. The runner prints and appends a row
to the [run history](docs/test-runs.md), including the image name, source
and disk SHA-256 for image boots. Commit the rows you want to share.
`last` shows the latest default and partial passes per tier. `bisect` checks candidates in
a temporary worktree using the selected tier and prints Git's first bad
commit. Use the same scope throughout the bisect.

Measured on the laptop with 2-CPU guests. Runs including containers
used 6 GiB of RAM and the others used 4 GiB. Times include static checks,
VM setup, selected tests and VM cleanup. The first two rows predate the
per-area quick split. The `change --base HEAD` run used guest and OS smoke
edits to verify area selection.

| Run | Smoke checks passed | Elapsed |
| --- | ---: | ---: |
| `scripts/test.sh change --base HEAD` | 18 | 5m 26s |
| `scripts/test.sh batch --area os` | 16 | 5m 50s |
| `scripts/test.sh change` | 79 | 8m 35s |
| `scripts/test.sh batch` with News Digest | 86 | 21m 39s |
| `scripts/test.sh full --area containers --match distroless` | 14 | 8m 44s |
| `scripts/test.sh full --area gui --match 'GTK\|Qt'` | 2 | 5m 44s |
| `scripts/test.sh change --area os --area runtimes --area doctor` from the default store | 20 | 10m 55s |
| `scripts/test.sh change --area os` with an archive override | 15 | 6m 30s |

With warm container archives, the batch finished below its 30–60 minute
target. The real-VM Go tests and fresh provisioning took 16m 36s combined.
The seven quick smoke areas took 4m 47s, including News Digest.

## GitHub from an Ubuntu VM

Sign in to `gh` on the host, then use `box new NAME --github`. For an existing
VM, stop it and run `box github on NAME` before starting it. Disable access
with `box github off NAME` while it is stopped. The guest uses the usual
`https://github.com` Git remote and GitHub CLI commands. Box stores the real
credential on the host. At startup the gateway logs the
[GitHub proxy mode](docs/credential-proxy.md#request-policy) for the host credential.

- **Trust** uses a fine-grained personal access token. GitHub enforces the
  token's repository access and permissions. Use GitHub rulesets to protect
  branches against force-pushes and deletion.
- **Strict** uses other host GitHub credentials. The proxy authenticates
  reviewed operations, verifies Git pushes, refuses explicitly denied
  operations, and forwards unlisted requests anonymously.

Fetch private release assets with `gh release download` or with GitHub's
`https://github.com/OWNER/REPO/releases/download/TAG/FILE` and
`https://github.com/OWNER/REPO/releases/latest/download/FILE` URLs.
Repository archives work through GitHub's ZIP and tar.gz URLs or
`gh api repos/OWNER/REPO/zipball` and `gh api repos/OWNER/REPO/tarball`.

In strict mode, workflow changes and dispatches are disabled by default.
Use `box github on NAME --allow-workflows` if this VM needs them. In trust mode,
GitHub decides which workflow operations the token can perform, and the flag has
no effect. Actions may run with repository secrets and permissions outside the
proxy.

If the strict-mode Git verifier exits during a push, the proxy refuses that push. Retry
to use a fresh verifier without restarting the VM. The host's
[proxy log](docs/credential-proxy.md#request-policy) records refusal categories.

## Experimental Claude Code and Codex proxies

Ubuntu VMs can opt into a host-managed subscription login with
`box new NAME --claude` and/or `--codex`. For a stopped VM, use
`box claude on NAME` or `box codex on NAME`, then start it. Use
`box-claude` or `box-codex` in the guest. To remove access, stop the VM,
run the matching `off` command, and start it again.

Native per-VM sign-in remains the default. Both proxies passed the
[owner-only billing checks](docs/credential-proxy.md#experimental-agent-proxies).
Review paid overflow settings before granting a guest access.

## Development

```sh
go test ./...                          # unit tests, no VM needed
HOMEBOX_E2E=1 go test ./e2e/...        # boots a real VM (several minutes)
shellcheck --shell=sh guest/*/*.sh
```

- [Design document](docs/plan.md): requirements, decisions and phases.
- [Code architecture](docs/architecture.md): packages and dependency rules.
- [Decisions](docs/decisions.md): why each design decision was made, and what was turned down.
- [Security model](SECURITY.md): what homebox protects, how, and what it doesn't.
- [Mac isolation review](docs/security-review-2026-11-28.md): controls, coverage and limits.
- [Linux isolation review](docs/security-review-2026-11-28-linux.md) covers controls, checks and remaining limits.
- [Guest smoke tests](smoke/README.md): development checks with a host-side container image cache for repeat runs.
- [Local test runs](docs/test-runs.md): recorded results by tier.
- [Mac host setup](docs/host-setup-macos.md): keeping a Mac on and reachable (work in progress).
- [Ubuntu host setup](docs/host-setup-linux.md): installing host prerequisites and contributor tools.
- [Image build recipes](images/README.md) for building project images locally.
- [Images, sleep and resume](docs/images-and-sleep.md): how they work underneath, for the builders.
- [Agent logins](docs/agent-logins.md): signing agents in once per host instead of per VM (design, not built).
- [Credential proxy design](docs/credential-proxy.md): host-held GitHub credentials and per-VM policy.
- [Agent proxy billing spike](docs/spikes/agent-proxy-billing.md): Claude Code and Codex placeholder tests and billing acceptance checks.
- [USB passthrough plan](docs/usb-passthrough.md): opt-in device passthrough on Linux hosts (planned, not built).
- [GPU passthrough plan](docs/gpu-passthrough.md): single-GPU passthrough on the Ubuntu host (planned, not built).
- [Agent factory](factory/README.md): running a bounded Codex build loop inside a guest.
- [Observability and the desktop app](docs/observability.md): status, live logs and the desktop app.
- [Desktop and CLI parity](docs/desktop-parity.md).
- [Desktop app design](docs/design/desktop-app.md) and mockups for
  [Overview](docs/design/desktop-mockups/Main.html),
  [Logs](docs/design/desktop-mockups/Logs.html),
  [Files](docs/design/desktop-mockups/Files.html),
  [Remote](docs/design/desktop-mockups/Remote.html) and
  [Terminal](docs/design/desktop-mockups/Terminal.html).
- [Remote desktop spike](docs/spikes/remote-desktop.md) compares display servers over SSH.
- [Linux GPU passthrough spike](docs/spikes/gpu-passthrough.md) records host readiness and the proposed VFIO validation.
- [Sleep and resume spike](docs/spikes/sleep-resume.md) records the Ubuntu QEMU results and macOS VZ research.
- [Box-in-box spike](docs/spikes/box-in-box.md) shows how to run Homebox inside an Ubuntu VM and explains doctor checks for overlapping IPv4 addresses.
- [Windows guest spike](docs/spikes/windows-guests.md) records Lima support and the Linux confinement preflight.
- [macOS guest spike](docs/spikes/macos-guests.md) records the Lima boot and networking findings.
- [Dedicated macOS VM account spike](docs/spikes/macos-vm-user.md) traces worker ownership and proposes a headless pilot.
- [Wails desktop spike](docs/spikes/wails-desktop.md): version, build isolation and native GUI verification.
- [Alternatives](docs/alternatives.md): off-the-shelf options compared with homebox.
- [To do](docs/todo.md) tracks unfinished work and verified milestones.
- [Initial Mac isolation spike](docs/spikes/phase0-macos.md) verifies Lima networking and confinement.
- [macOS UDP and ICMP spike](docs/spikes/udp-macos.md) records the socket-backed gateway experiment.
- [Agent login spike](docs/spikes/agent-logins.md) records the credential experiments.
- [Instructions for agents](AGENTS.md)
