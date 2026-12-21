# homebox: code architecture

How the `box` code is laid out. [plan.md](plan.md) says *what* we build and why;
this file says where each piece lives and which way dependencies point. If the
two disagree, plan.md wins.

## Packages

```
cmd/box            CLI entry point and confined process dispatch
desktop/           independent Go module with Wails and embedded React/Vite output
internal/wiring    assembles the local app.Service for both entry points
internal/cli       commands, flags, output; calls app and manages boot job setup
internal/app       use cases (new, start, stop, rm, ls, ssh, ports, ssh-config,
                   doctor, host init, status, top, logs, desktop); the only place that knows the order of steps
internal/vm        Driver interface and value types (Spec, Instance, Endpoint, ...)
internal/vm/lima   the Lima driver: writes Lima YAML, runs limactl
images/            local image recipes and embedded credential checks
internal/diskcopy  clones or sparsely copies raw disks and validates qcow2 images
internal/guest     loads guest profiles (images + provisioning steps)
guest/             the profiles themselves, embedded in the binary:
  common/          distro-independent tool layer (POSIX sh)
                   Node, Python and uv via mise
  ubuntu/          Ubuntu LTS: image, apt packages, services
  macos/           macOS 27: restore image, boot configuration and doctor
internal/autostart renders and configures systemd and launchd jobs
internal/state     box's own records (one file per VM) and port allocation
internal/egress    public-address policy, host interface checks and bounded daemon log
internal/confine   OS-specific sandbox profiles for the VM's host process and
                   network daemon (macOS: Seatbelt; Linux: Landlock and seccomp)
internal/vmnet     per-VM network daemon, IPv4 gateway and process monitoring
internal/relay     publishes the driver's loopback SSH port
internal/isolation app.Isolation: starts vmnet and confines the VM around it
internal/sshx      runs commands and scripts in a VM over the system ssh client;
                   reads guest public host keys and renders OpenSSH config and pins;
                   opens a Go SSH transport using saved pins for the remote desktop
internal/displayproxy  scopes HTTP and WebSockets to one authorized browser session
                       and dials the guest over its caller's pinned SSH transport
internal/doctor    host-side controls and reporting for isolation checks
internal/hostinfo  host sizing, process liveness and VM resource usage
internal/untrusted cleans text that came from a VM (escape sequences, control
                   characters) before box prints it
internal/execx     a small process-runner interface, so code that shells out
                   can be tested with a fake
docs/              design, operations, test records and spike findings
e2e/               opt-in CLI lifecycle tests against a real VM
factory/           optional Node.js agent supervisor and Ubuntu user unit
scripts/           local test runner, link checker and Ubuntu host setup
smoke/             guest development suites and host-side fixtures
spikes/            experimental implementations and test fixtures
.github/           GitHub workflows
```

## Dependency rules

- On Ubuntu, the desktop module's Wails build uses GTK4, WebKitGTK 6.0
  and X11 headers. See the [desktop build dependencies](host-setup-linux.md#install-desktop-build-dependencies).
- CLI and desktop both call `app` and get the local service from
  `internal/wiring`. The desktop binds local status, logs and VM actions to the
  web view; its daemon executable is the sibling `box` inside the app bundle or Linux build directory.
  Desktop wiring supplies standard Homebrew and system tool paths on launch.
  The CLI retains its environment and supplies its own daemon executable.
  The desktop's [SSH source](../internal/app/remote.go) uses the laptop's
  OpenSSH configuration and shares the local probe's parser and limits.
- Only `internal/wiring` imports `internal/vm/lima`. The rest of box sees `vm.Driver`.
  Lima's YAML and `limactl` stay in `vm/lima`. The driver supplies paths
  needed by the rest of box, including its host-process log via `vm.Instance.HostLog`.
  `vm.Driver.Resize` changes a stopped VM's configured size, reported through
  `vm.Instance.Size`. [The application](../internal/app/resize.go) records the
  intended size before the driver edits its config. On interruption, a repeat
  `box resize NAME` reconciles that record against the driver's configured size.
  [The Lima driver](../internal/vm/lima/resize.go) stages its config edit before
  replacing the file. Lima grows the boot disk on start and Ubuntu cloud-init
  grows the root partition and filesystem.
- [`desktop/session`](../desktop/session) owns a pinned SSH connection per
  active VM. Terminal tabs lease that connection and open independent PTY
  channels. The web view pulls bounded chunks and waits for xterm.js to
  consume each chunk before requesting more.
- `box desktop --install` runs the embedded [Ubuntu desktop layer](../guest/ubuntu/desktop.sh)
  over pinned SSH. Systemd starts Xfce on demand and keeps it alive independently
  of viewer connections. The guest service owns its Xauthority file under
  `/run`. The optional layer includes `xclip` for the app's explicit clipboard
  transfers over pinned SSH. The host proxy keeps browser session credentials in memory.
  `internal/displayproxy` accepts a dialer for its fixed guest endpoint and
  owns the local listener and HTTP connections. Its caller owns SSH and
  cancels the proxy when SSH is lost. The app leases that connection from
  `desktop/session` and overlays a native WebKit view on the selected tab.
  WKWebView on macOS and WebKitGTK on Linux use independent native
  configuration and nonpersistent website data. The Linux view overlays the
  app's WebKitGTK widget within the existing GTK window. See the
  [macOS](../SECURITY.md#macos-guest-viewer) and
  [Linux](../SECURITY.md#linux-guest-viewer) viewer policies.
- `desktop/session` also leases a shared SFTP channel per SSH transport for
  the Files tab. Its bounded listings use pkg/sftp v2's directory handle
  API. The pinned upstream revision includes bounds on directory entry and
  extended attribute counts in protocol packets. The frontend lazy-loads the Monaco editor and bundled workers when a
  text file opens.
- Desktop dependencies stay in `desktop/go.mod`. The root module never
  imports the desktop module or Wails.
- Drivers know nothing about profiles, ports policy or egress. They get plain
  values (`vm.Spec`, `vm.StartOptions`).
- `guest` knows nothing about drivers beyond `vm.Image`.
- `egress` policy is pure (no I/O) and is the single source of truth for
  "is this address allowed".
- Code that shells out takes an `execx.Runner`, so unit tests use a fake.
  Tests that boot real VMs are opt-in (see Testing).

## The VM layer

Box manages VMs through Lima on every host
([decision](decisions.md#vm-layer)). Lima never runs guest code. Its driver
hands that to a VM process, which runs the guest on the CPU's hardware
virtualization through a hypervisor in the host kernel:

| Layer | macOS host | Linux host |
|---|---|---|
| Hypervisor in the host kernel | XNU, used through Hypervisor.framework | KVM, used through `/dev/kvm` |
| VM process: virtual devices, firmware, boot | Apple's sandboxed Virtualization process (VZ) | `qemu-system-x86_64`, started through [`homebox-qemu`](#the-homebox-qemu-launcher) |
| Lima driver (`vmType`) | `vz` | `qemu` |
| Box | `internal/vm/lima` writes Lima YAML and runs a confined `limactl` | same |

- Box chooses the driver per host OS in [`backend`](../internal/vm/lima/config.go)
  and writes it into each instance's YAML. It doesn't use Lima's default.
  No box VM uses QEMU on a Mac, though Lima supports QEMU there.
- Each guest vCPU is a host thread, scheduled by the host kernel. Guest
  instructions run directly on the CPU; device access exits to the VM process.
- Lima supplies what a bare VM process lacks:
  - image download, caching and disk preparation, including the offline
    macOS install;
  - the cloud-init or configuration ISO, and readiness probes;
  - the hostagent with its SSH and HTTP forwards;
  - start, stop and status for the instance.
  
  Box adds policy around Lima: the gateway NIC, confinement, pinned SSH and
  guest profiles.
- Only VZ can run macOS guests. The Windows profile runs on the QEMU driver.

### The homebox-qemu launcher

On Linux, box sets Lima's `QEMU_SYSTEM_X86_64` variable to `homebox-qemu`
when it starts the confined `limactl` ([profile_linux.go](../internal/confine/profile_linux.go)).
`homebox-qemu` is a symlink to the box executable, which recognizes the name.
Lima runs it as if it were QEMU. Stock Lima has no settings for these
controls, so the launcher applies them between Lima and QEMU:

1. Passes Lima's standalone capability probes (`--version`, `-accel help`
   and similar) through unchanged.
2. Rejects network arguments other than the two expected backends:
   - It rewrites Lima's SLIRP NIC to `restrict=on,ipv6=off` with only the
     loopback and Unix SSH forwards.
   - It requires the second NIC to be a connected stream socket whose peer is
     this VM's gateway socket.
3. Prepares QEMU's output files as regular files, refusing symlinks.
4. For the Windows profile, it does three swaps (see
   [Networking and isolation (Linux)](#networking-and-isolation-linux)):
   - starts `swtpm` over a socketpair;
   - replaces Lima's read-only firmware with Secure Boot code and the
     instance's writable variable store;
   - substitutes the private answer ISO.
5. Applies QEMU's Landlock and seccomp policy, then writes the PID that the
   gateway and doctor use to identify QEMU.
6. Replaces itself with `/usr/bin/qemu-system-x86_64` through `exec`. The PID
   and the confinement carry over, and no wrapper process remains.

Later work that needs extra QEMU arguments, such as
[GPU](gpu-passthrough.md) or [USB passthrough](usb-passthrough.md), goes
through this launcher.

The [sleep and resume spike](spikes/sleep-resume.md) exercised QEMU's
instance-local monitor under this confinement. Box has no sleep or wake
lifecycle commands yet.

## Host state

Box stores its host state under `~/.homebox` (`HOMEBOX_HOME` overrides it).
The opt-in SSH installer adds an Include to `~/.ssh/config` and backs up the
original if it exists.

```
~/.homebox/
  host.json             host settings (LAN publishing, laptop SSH keys)
  boxes/NAME/box.json   one VM's record: profile, size, index, ports, SSH pins
  boxes/NAME/doctor.json latest doctor time, check counts and failing check names
  boxes/NAME/provision/ latest run (last.json) and five owner-only UTC-named logs
  ssh/config           local OpenSSH aliases (opt in via an Include)
  ssh/known_hosts      public host keys indexed by the aliases
  boxes/NAME/...        per-VM runtime files (sandbox profile, gateway socket, daemon PID and log)
  images/IMAGE/         raw or qcow2 disk, metadata and macOS checkpoint platform files
  lima/                 LIMA_HOME for the Lima driver, separate from any
                        Lima VMs the user runs themselves
```

The desktop stores added SSH aliases in its own
[`settings.json`](observability.md#desktop-implementation-decisions).
The laptop's SSH config and pins stay under `~/.ssh`.
The desktop app reads the same local records as the CLI. Its
[lifecycle service](../desktop/lifecycle.go) checks for saved host settings
and calls the shared app operations. It keeps a bounded tail of the active
operation's output in memory and reads step names from the provision record.

The [smoke runner's image archives](../smoke/README.md#container-image-cache)
live in the host's user cache, separate from box state and VM lifecycles.

### Autostart

The `autostart` field in each box record stores whether the owner wants it
running after a host restart. Start sets it after the VM starts, New after
provisioning, and Stop clears it after the VM stops. Older records without
the field are unmarked. Internal image builders leave it unset.

The OS runs `box autostart run` as the owner. The job takes the state lock
per VM, checks the mark again under that lock, and uses the regular start
operation. A failed VM or unreadable record is logged and the job continues
through the inventory. It returns a failure if any record failed.

### Host state volume headroom

The [state store's free-space check](../internal/state/space_policy.go) measures
the default volume for VM disks and saved images. VM creation and startup
check it before creating or launching the instance. Image saves, imports and
copies check it before staging the destination disk. See the
[storage limits](../SECURITY.md#not-covered).

## Ports

Each VM gets a small index `n` (1–99) when created. All its host ports derive
from `n`, so they stay the same across restarts:

| Port | Bound on | Serves |
|---|---|---|
| `2200+n` | `127.0.0.1`, or `0.0.0.0` with LAN publishing | SSH, via box's relay to the driver's SSH port |
| `10000+100n …` | same | HTTP: guest ports `8000 …`, one static driver forward each |
| `32200+n` | `127.0.0.1` | the driver's own SSH forward (internal) |

LAN publishing is a host setting (`box host init --lan`).

## Networking and isolation (macOS)

The [macOS networking spike](spikes/udp-macos.md) established the two-NIC
design. Lima's built-in NIC handles inbound SSH and static HTTP forwards.
The second NIC connects to box's IPv4 gateway over a Unix socket. The
[Go network config](../internal/vmnet/config.go) supplies the socket NIC MAC
and expected DHCP subnet to [Ubuntu provisioning](../guest/ubuntu/network.sh).

Lima 2.3.0 dials the socket at launch. On macOS, the VZ network device has a
datagram file-handle attachment. Lima's
[packet bridge](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/network_darwin.go#L59-L104)
translates between that attachment and one gateway stream. The bridge has no
redial path. A Lima change could reconnect the bridge while keeping the
datagram attachment, or use Virtualization.framework's
[runtime attachment setter](https://developer.apple.com/documentation/virtualization/vznetworkdevice/attachment)
to install a new attachment and bridge.
On Linux, Lima [dials the socket and passes it to QEMU](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/qemu/qemu_driver.go#L893-L925)
as a connected descriptor. On EOF, QEMU's
[stream backend](https://github.com/qemu/qemu/blob/v10.2.0/net/socket.c#L154-L185)
closes that descriptor and can accept again only in listener mode.
Recreating the socket path does not reconnect either driver. Box reports a
dead daemon, and a stop/start creates a fresh attachment.

The daemon [accepts one connection](../internal/vmnet/gateway.go) and owns
the frame decoder and network stack for that session. Retaining the daemon's
end of the stream in another process can suppress EOF, but the new worker
can start mid-frame, and the old worker's buffered bytes and active flows
are lost. A frame-aware supervisor or a driver-level reattachment would
need to preserve the VM's attachment identity across recovery. On Linux,
the launcher verifies the connected gateway peer path and stream type, and
doctor checks that the running QEMU still holds a connected stream.
The relay separately uses a pidfd to authenticate QEMU's SSH listener.
On macOS, the relay checks the recorded host process and its TCP listener.
See the
[recovery decision](decisions.md#gateway-socket-recovery).

On Ubuntu 26.04 with Lima 2.3.0 and QEMU 10.2.1, a killed gateway daemon
was reported by both status and doctor. Restarting the VM restored public
egress and doctor passed.

1. Box starts `box _vmnet NAME` under its own Seatbelt profile. The daemon
   binds an owner-only Unix socket in the VM's run directory and accepts
   one attachment. It provides DHCP and uses gVisor netstack to terminate
   guest TCP and UDP and handle IPv4 echo. Every new flow checks the numeric
   destination against the shared egress policy and the host's current
   interface networks, including loopback aliases, before opening a host socket. The daemon bounds flow
   count, connection attempts, idle time and denial logs. Each VM has 1,536
   active flow slots and admits up to 500 new flows per second with a burst of
   1,536. DNS over UDP releases its slot after two seconds of inactivity.
   The daemon logs capacity and rate refusals.
2. Box starts Lima under a separate Seatbelt profile. Lima can connect to
   its own SSH forward, its runtime sockets and the gateway's exact Unix
   socket. It can bind only its SSH, HTTP forward and runtime sockets.
   Host loopback and Lima's host DNS are disabled.
   [Both profiles](../internal/confine/profile.go) default-deny file reads
   and Mach lookups. Lima can look up Virtualization.framework, the macOS
   directory helper, and the directory service's account-info and membership
   endpoints. The network daemon has no Mach lookup exceptions and can read
   the driver's exact PID file.
   Lima's `TMPDIR` is inside its own instance directory. System library
   paths include the dyld caches and exclude the APFS Data volume alias.
   [Doctor](../internal/doctor/sandbox_darwin.go) probes the installed
   profiles against host files and the notification service.
   The [dedicated account spike](spikes/macos-vm-user.md) traces the ownership,
   launch domain and client changes a second host-side boundary would need.
3. Guests use the second NIC for IPv4 egress and contact public DNS
   resolvers directly. Ubuntu provisioning removes the old proxy settings,
   redirects and Docker resolver override. The built-in NIC remains
   confined if guest root changes its routing. The socket daemon discards
   IPv6 Ethernet frames and unsupported IPv4 protocols before stack
   processing. It creates IPv4 host sockets only.
4. The daemon opens the published SSH relay after observing the driver
   host process. It checks the listener and the watched process's kernel
   start time before and after each upstream dial. On macOS the check reads
   the host process's socket descriptors using `proc_info` inside Seatbelt.
   The Linux implementation matches the listener inode to descriptors in
   `/proc`. On macOS a kqueue process-exit notification closes the listener
   and active forwards. `box stop` stops the guest before releasing the daemon.

Known limitations ([to do](todo.md) tracks follow-ups):

- Public egress supports IPv4 TCP, UDP and ICMP echo. IPv6 and other IP
  protocols are outside this gateway's scope.
- A router with NAT reflection can reflect connections to its public IP
  back to a LAN port forward. Turn off NAT reflection on such routers.
- Restart the VM to reconnect its socket NIC after daemon failure. The
  built-in NIC cannot take over public egress.
- The daemon has outbound IPv4 access so it can enforce the destination
  policy. A compromise of the daemon could bypass that policy. Already
  established flows retain their admission decision until they close.
- The separately sandboxed Virtualization process runs the VM. The driver's
  host process can modify its own instance files, including disks and logs,
  and Lima's shared `networks.yaml`. Apple marks `sandbox-exec` deprecated.
  Apple can change service names and system paths across releases. The
  current allowlist was exercised on macOS 15.5 with Lima 2.3.0. On macOS
  27.2.1, Virtualization.framework reported a cache directory error after
  Seatbelt denied the directory helper lookup. The Lima profile includes the
  helper and group membership lookup for cache directory resolution. See the
  [scratch VM check](host-setup-macos.md#check-sandbox-compatibility).
- Lima's virtual gateway may answer ICMP echo within its userspace stack.
  Doctor uses TCP and UDP loopback canaries to test access to host services.

Box reads public SSH host keys over the driver's verified SSH connection
during start and provisioning. It stores them in the box record along with
the driver's identity path, and rebuilds the local OpenSSH files from those
records. Laptop exports use the same pins and the laptop's own identity.

### macOS guest bootstrap

The [macOS profile](../guest/macos/profile.yaml) selects the restore image.
Lima installs it offline and prepares the guest disk. At each confined
start, Lima creates the read-only configuration ISO and runs the
[profile's boot script](../guest/macos/boot.sh) as guest root. Lima's
readiness probe checks that the script completed for the current boot
before box publishes the saved SSH configuration. The profile clears
DNS and the default route from the SSH service and gets the egress
address from the gateway's DHCP lease. The gateway answers ARP for its own
address so macOS can check whether its lease address is in use.

Stock Lima 2.3.0 requires its graphics device for this guest. VZ can finish
the guest shutdown without Lima emitting its final host-agent event.
The driver checks Lima's instance status while waiting for that event
and ends the wait when the instance is stopped. Saved disks and the
Ubuntu-specific desktop and journal features are outside this profile.
The local [macOS installer checkpoint](images-and-sleep.md#images) stages
the patched disk, hardware model and auxiliary storage from Lima's offline
create step. The normal confined boot path validates a disposable clone
before the image store exchanges its staged and published directories.
The optional Xcode layer uses `cache/xcode/VERSION` in the same store.
Lima attaches a per-instance copy as read-only VZ media and guest bootstrap
mounts that volume before reporting readiness.

## Networking and isolation (Linux)

Lima 2.3.0 prepares the cloud image before starting the VM. Box confines
`limactl start` and its descendants, and starts the gateway daemon under
its own profile. The QEMU binary override points to a box-owned
[launcher](#the-homebox-qemu-launcher) that accepts Lima's capability probes and validates both network backends
before exec. The built-in SLIRP NIC retains its loopback SSH forward and
adds a Unix SSH forward for the relay. Only the socket NIC has outbound
access through the existing shared IPv4 policy.

Lima connects the gateway socket and passes its descriptor to QEMU. QEMU
can consequently deny `connect(2)` and datagram sockets in its own seccomp
profile. The gateway daemon verifies QEMU's Unix peer with `SO_PEERPIDFD`,
using the pidfs identity written at QEMU launch. It monitors that same
process with a pidfd. Doctor checks the same recorded identity and inspects
the running QEMU command line and its connected gateway descriptor. This
avoids granting the daemon read access to other
processes' files in `/proc`. OpenSSH static forward sockets use the configured
loopback or LAN binding.

The opt-in Windows launcher prepares the Microsoft-keyed OVMF variable
store before applying the hostagent policy. For a Windows launch, the
wrapper replaces Lima's read-only pflash firmware argument with the
Secure Boot code and the instance's writable variable store. It starts
`swtpm` with a dedicated state directory outside QEMU's runtime directory
and passes one socketpair endpoint to each process. The Windows Lima
configuration leaves Lima's own TPM wiring disabled. For Windows
installer profiles, the driver stages a per-instance Joliet answer ISO
and writes the expected guest host key to Lima's pin file before launch.
The wrapper substitutes the private answer ISO and a no-prompt optical
overlay from the verified Windows installer media (Server 2025 or Windows 11). It uses Windows inbox SATA
and Ethernet drivers. The Windows startup task waits for the private
ingress address before starting the native OpenSSH service.

Windows desktop sessions use the pinned relay to open an SSH channel to
TightVNC on guest loopback. The CLI and native app serve the embedded
noVNC client via the existing short-lived browser proxy. That proxy
requires its one-time bootstrap token and scoped session cookie, then
checks the WebSocket Host and Origin before tunnelling binary RFB
frames. No guest VNC port is published. The same SSH connection reads
the per-guest credential, which Windows protects with DPAPI.

Landlock checks TCP ports. QEMU and its parent profile permit port zero
because libslirp reserves an ephemeral loopback source port for each
Unix-forwarded connection. Landlock ABI 6–8 scopes abstract Unix sockets
and signals. The Lima hostagent and gateway daemon use pathname Unix
sockets, whose destination paths those ABIs cannot constrain. The
hostagent's TCP connect rule limits the driver's SSH port, and normal
operation dials loopback. Landlock's TCP rule applies to any IPv4
destination on that port. The daemon needs IPv4 sockets to enforce the
gateway's destination policy. These are process-confinement limits if a
host helper is compromised. The QEMU process cannot initiate connections.

The Linux x86-64 Lima driver uses the host CPU model with VMX and SVM
masked by default. For a VM created with `--nested-virt`, the box record
allows the native host CPU features. Box reconciles the CPU model before
starting stopped QEMU instances, including records written before the flag
existed. See the [Android smoke area](../smoke/android/README.md).

In a [nested Ubuntu guest](spikes/box-in-box.md#doctor-and-overlapping-ipv4-addresses),
an outer endpoint can have the same IPv4 address as an inner uplink. The
[guest doctor script](../guest/common/doctor.sh) sends overlapping ICMP deny
probes through the selected NIC at the Ethernet layer. It resolves the
virtual router with ARP, sends the echo with the original IPv4 destination,
and waits on that NIC for the matching reply.

Linux host support currently targets x86-64 Ubuntu, KVM, and QEMU 10.2
with Unix SLIRP forwarding. Linux supports saved qcow2 disks and a native
GTK desktop viewer. [Autostart](host-setup-linux.md#start-vms-at-host-boot)
uses the systemd user manager with lingering. GPU passthrough remains a
[spike](spikes/gpu-passthrough.md). The gateway's IPv4, NAT reflection and
existing-flow limits apply here as well.

## Experimental agent credential proxies

[`internal/agentproxy`](../internal/agentproxy) owns the Claude Code and Codex
request policies and Codex refresh. [`internal/proxytls`](../internal/proxytls)
issues separate agent and GitHub leaves from their respective host CAs.
The existing per-VM gateway routes opted-in synthetic destinations to the
agent handlers. GitHub, the agent handlers and the Codex broker use the
[same bounded DNS fallback](../internal/vmnet/proxy.go) after checking
their own upstream allowlists. See the [credential proxy design](credential-proxy.md#experimental-agent-proxies)
for guest wrappers and host state.

## GitHub credential proxy

[`internal/githubproxy`](../internal/githubproxy) owns TLS material, request
policy and Git push verification. The host launcher delivers a limited
certificate and its key, public upstream trust roots, and the host credential
over an inherited descriptor. The gateway serves two synthetic destinations
inside netstack and uses the existing public IPv4 egress checks upstream. A
read-only download can use a second upstream request to GitHub's delivery
hosts. The delivery hosts have no guest-facing listeners. In strict mode, a
second inherited channel connects the gateway to a [worker supervisor](../internal/vmnet/github_supervisor.go)
that hands it a socket to an offline, separately confined Git verifier. The
supervisor has no credentials and can replace the worker without granting
process creation to the macOS gateway. Each worker uses a private temporary
directory under the VM's host-side `git-worker` directory, outside the gateway's
writable `run` directory. See the
[verification policy](credential-proxy.md#push-verification-decision) for
resource bounds and recovery behavior. Trust mode skips the supervisor and
worker and relies on GitHub to validate pushes.

## Status on the host

`box ls` reads host-side records and reports host process uptime. `box status`
and `box top` add guest readings, including guest uptime when available, by
running the bundled read-only [probe](../guest/common/status.sh) over SSH.

On macOS, box matches a Virtualization process's open disk descriptor to the
instance's exact disk path and file identity. It queries open files once per
sample and checks that each matched PID retains the same kernel start time
through the CPU and memory sample. The hostagent is identified by
its PID file and command line. Its measurements appear separately, or as a
labeled fallback when a Virtualization process cannot be identified. The
`host.memory_bytes` and `hostagent.memory_bytes` JSON fields report macOS
physical footprint from `proc_pid_rusage`. Each listener's `processes` field
contains the process names and PIDs available from the guest's `ss` output.

Linux reads QEMU and hostagent process statistics from procfs. The samples
report resident bytes and CPU use averaged over each process's lifetime.

## Desktop settings

The desktop [Settings service](../desktop/settings.go) calls the same port,
resize, SSH export and pinning operations as the CLI. Port and size edits
require a stopped VM. New VM uses the shared service to list compatible saved
images, check nested virtualization support, and validate creation options.
The app compares the reviewed fingerprints against
the current saved and detected fingerprints inside the shared re-pin lock.

## Testing

- `go test ./...` runs unit tests only; they need no VM, network or Lima.
- The macOS CI runner separately builds the desktop bundle. Native window
  automation runs in a signed-in macOS session with Accessibility and Screen
  Recording permissions. See the [spike](spikes/wails-desktop.md).
- `HOMEBOX_E2E=1 go test ./e2e/...` boots real VMs on this machine.
- CI runs ShellCheck on guest scripts. The [local test runner](../README.md#testing)
  checks shell scripts across the checkout, selects smoke areas by changed
  path, and keeps VM state and test logs separate from the regular box store.

## Guest agent factory

The optional [agent factory](../factory/README.md) runs in a Linux guest as
the SSH user. It uses the guest's Node.js, Git and Codex CLI. The supervisor
publishes to the project's existing origin and writes local status files that
the operator can read over SSH. The Ubuntu systemd user unit is an optional
launcher.
