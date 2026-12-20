# A dedicated macOS VM account

Scope is the host account that runs Lima VZ on macOS. The proposed additional
boundary is a dedicated, unprivileged account with no interactive login. Keep
both existing Seatbelt profiles. The unprivileged spike establishes the
launch requirements and the checks for a live pilot. The account and the live
pilot require separate owner approval.

## Unprivileged results

With a clean environment and scratch home, a signed CLI probe reported
`VZVirtualMachine.isSupported=true` and validated a minimal EFI configuration
with its own scratch variable store. It created no VM. Lima's
`validate --tty=false --fill template:_images/macos-27` passed and left its
scratch Lima state empty. These checks ran under the current user. Runtime
boot, cache lookup, helper UIDs and listener inspection from a dedicated
account remain to be verified.

## Headless launch

Lima VZ uses Apple's entitlement-gated Virtualization framework. The installed
Lima 2.3.0 on Apple silicon macOS 27.2.1 carries
`com.apple.security.virtualization`. Apple's configuration validation checks
the entitlement. The OS also runs a separate Virtualization process. The pilot
needs to verify its effective UID as well as Lima's, and which account owns its
cache and disk files. Lima's Seatbelt profile already allows the required named
Virtualization and directory-service Mach lookups. See [Apple's entitlement
documentation](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.security.virtualization)
and the [current process model](../architecture.md#the-vm-layer).

Start with an Ubuntu guest on this Mac using stock Lima 2.3.0. Homebox
leaves Ubuntu's display unset, Lima defaults it to `none`, and VZ only
requests the host viewer for `default` or `vz`. Use the normal confined
`box` path with loopback publishing. The pilot needs no desktop viewer,
Rosetta, nested virtualization, host mounts or credential proxy.
See [Homebox's config](../../internal/vm/lima/config.go),
[Lima's display default](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/limayaml/defaults.go),
[VZ's GUI check](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vz_driver_darwin.go)
and [Lima's start path](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/instance/start.go).

An explicitly invoked `sudo -u` command with a clean environment tests the
worker UID and file ownership. It can still have the caller's launch context,
so success there leaves the boot-time system domain unverified. A system
LaunchDaemon with `UserName` and `GroupName` runs the job under the worker UID
in the system bootstrap domain. A LaunchAgent requires a login session.
`launchctl asuser` changes Mach bootstrap context and preserves the caller's
credentials. If both paths fail, capture the first error and stop. Keep the
sandbox, home modes and Mach ACLs in place. See [Apple's launchd configuration
guide](https://developer.apple.com/library/archive/documentation/MacOSX/Conceptual/BPSystemStartup/Chapters/CreatingLaunchdJobs.html),
the host's `launchctl(1)` and [Homebox autostart](../../internal/autostart/launchd.go).

## Ownership and control path

- **Worker state.** Run the CLI, Lima, the hostagent and the per-VM gateway under
  the same worker UID during the pilot. Use a short, private HOME and
  `HOMEBOX_HOME`. Homebox sets `LIMA_HOME` to the store's `lima` directory, and the
  confined launcher puts `TMPDIR` inside the VM runtime. Inspect owners and
  modes for the box records, disk, VZ auxiliary storage, caches, Lima keys,
  PID files, logs and Unix socket. Preserve the short Unix socket paths.
  Avoid a second unrestricted copy of an existing owner's state. A shared
  worker UID is also one discretionary-access boundary across VMs.
  [Service wiring](../../internal/wiring/service.go) ·
  [Seatbelt launch](../../internal/confine/profile_darwin.go)
- **Gateway and relay.** Keep the socket NIC, per-VM gateway and the VZ user
  NIC used for inbound SSH. `_vmnet` requires its socket directory to be
  mode `0700` and owned by its effective UID. It watches the Lima hostagent
  through its PID file and kqueue. On macOS the relay identifies the
  loopback listener through `proc_info` before and after dialing. Keep the
  checked process and relay under one UID so this check stays local to the
  worker. A second store does not reserve host-wide ports, so reserve its
  index separately and check both SSH ports and its 100 HTTP forwards.
  [Gateway launch](../../internal/isolation/host.go) ·
  [Socket ownership](../../internal/vmnet/daemon.go) ·
  [Listener identity](../../internal/vmnet/listener_darwin.go)
- **SSH pins and client identity.** Box establishes guest host pins through
  the local driver during provisioning and checks them on start. It writes
  private local state and exports the guest public pins for a separate
  client. Give the pilot guest a throwaway public key with
  `box host init --authorized-key`. The owner client should use its own
  private key and a separate pins file through the published loopback
  relay. Compare the first pins with the guest's host public keys over
  `box ssh`, then reuse those pins on restart. A mismatch should fail
  closed. Never give the owner client the worker's Lima key or give the
  worker the owner's SSH agent.
  [Pin lifecycle](../../internal/app/ssh_config.go) ·
  [Client options](../../internal/sshx/config.go)
- **Desktop communication.** The desktop app currently constructs the
  same local service as the CLI and opens its private store directly.
  Local lifecycle, logs, process inspection and CLI-style local connections
  therefore need a worker-side service boundary before they can manage
  worker-owned state. Start by proving the CLI. For a future desktop
  integration, keep SSH data connections direct and pinned. Route local
  management through a local interface with explicit caller authorization
  and specific operations. Keep the worker's state and keys private,
  and keep remote hosts on the existing pinned SSH path. No management
  IPC implementation is selected here.
  [Desktop service wiring](../../internal/wiring/service.go) ·
  [Remote source](../../internal/app/remote.go)
- **Credentials.** Use a signed-out pilot. Today the launcher gets the
  GitHub credential as its own user and passes it over a private descriptor
  to the opt-in gateway. A worker UID cannot inherit that owner login
  safely as part of its environment or home. Any later owner-to-worker
  handoff needs its own review. The owner should retain their login files,
  agent sockets and CA signing key, and the VM-facing process should
  receive only the credentials explicitly needed for an opted-in VM.
  [Credential proxy boundary](../credential-proxy.md#routing-and-trust)

## Image choice and space

Use the [pinned arm64 Ubuntu cloud image](../../guest/ubuntu/profile.yaml).
It contains no owner guest account or development state and lets Lima
provision the worker's guest login from a clean disk. On this Mac, the
matching Lima cache held a 0.88 GiB download and a 3.50 GiB logical
raw conversion occupying 2.44 GiB on disk. These are cache measurements.
The pilot has yet to measure guest writes or the low point in host free space.

The pilot copies the public cache entry with macOS `clonefile(2)` on one
APFS volume. It verifies the downloaded payload against the profile and the
existing raw conversion against the owner's trusted cache metadata.
[Stock Lima](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/instance/start.go)
skips downloading and converting the image when the instance already has a
disk. Stock `limactl create` [also prepares the disk](https://github.com/lima-vm/lima/blob/v2.3.0/cmd/limactl/start.go#L565-L583).
A build-time Go overlay in the scratch `box` binary bypasses that command.
It stages the usual Ubuntu config, version and worker SSH key as in the
[saved-image path](../../internal/vm/lima/image.go), then clones the verified raw file directly to the instance disk and extends it
to 20 GiB with a sparse truncate. Both operations must succeed before the
usual confined start. There is no disk byte-copy fallback. The checkout,
installed `box`, signed Lima binary and Seatbelt profiles are unchanged.

[Homebox's 10 GiB floor](../../internal/state/space_policy.go) is an
admission check for starts and image writes. Budget that floor **plus**
peak copy, copy-on-write and provisioning writes, including host logs
and any concurrent growth. Start with 20 GiB host free as a working
estimate for the cached path, and check actual free space before launch
and before the system-domain restart. The 20 GiB guest capacity is
logical. If reuse fails, revisit the budget instead of authorizing an
automatic download or additional copy. Measure host free space with
`df -k` and file allocation with `du -k` or `stat -f '%z %b'`
(the latter reports logical bytes and allocated 512-byte blocks).
APFS clones share extents, so summing per-file block counts overstates
unique space. The earlier 85 GiB estimate was for the deferred macOS
fresh install. The [macOS spike](macos-guests.md) observed a 23.84 GiB
restore download and 25.8 GiB allocated after first boot of a 40 GiB disk.

A small, trusted, signed-out Ubuntu VZ image with its EFI metadata could
skip full provisioning. [Image restore](../../internal/app/provision.go)
uses the **current host account name** as the new guest login.
`BaseUser` belongs to managed-base selection. The saved disk can retain
its original guest user, keys and files. The [restore boot script](../../internal/vm/lima/image.go)
adds a missing login, refreshes SSH host keys and machine ID, and Homebox
creates a worker-local Lima key for initial access. Lima supplies the
public key to the new guest login. Homebox pins SSH before adding the
pilot client public key. A separately reviewed transfer could stage only
`image.json` and the disk from an audited offline image, preserving the
metadata and its EFI state. `box image copy --from-home` accesses and
locks its source store, and warns on a sparse fallback. The subsequent
restore can fall back silently through [`diskcopy.File`](../../internal/diskcopy/copy.go).
Use the public cache route here to avoid granting access to the owner's
store or depending on a clean saved guest account and a second disk clone.

## Pilot for owner review

Review [pilot.sh](../../spikes/macos-vm-user/pilot.sh) before authorizing a
live run. The script needs one privileged invocation so it can create the
temporary account and load the temporary system job. All builds and reads
of the owner's checkout, cache and evidence directories run as the invoking
owner. Guest lifecycle commands run as the worker. The script uses a
clean environment and shares only the tools, the verified public image
cache entry and the throwaway SSH public key with the worker.

Before approving the invocation, confirm these preconditions.

- Run from the owner account on Apple silicon with working command-line
  tools, Go and Node. Provide absolute paths to the reviewed checkout,
  the stock signed Lima 2.3.0 prefix with the matching `share/lima` tree,
  and the Go and Node executables. Install and verify those tools beforehand.
  Signature validity and the virtualization entitlement are checked again
  on the staged binary. Use a trusted checkout and tools prefix.
- The matching signed-out arm64 Ubuntu download and trusted raw conversion
  must already be in the owner's default Lima cache. The cache and scratch
  directory must be on the same APFS volume. Allow at least 20 GiB free
  at each launch, two vCPUs and 4 GiB guest RAM alongside existing work.
- Include every other Homebox store as an extra absolute argument,
  including any custom `HOMEBOX_HOME`, other accounts' stores readable by
  the owner, and test state outside the standard scratch paths. The script
  includes the owner's default store and both `.hb-*` and `.hb-*/state`
  scratch stores in the owner's home automatically. Postpone if a known store
  is inaccessible. The inventory uses stopped as well as running records,
  including custom host ports, and checks TCP listeners and UDP endpoints.
- Coordinate a window with other launchers. Existing workloads can keep
  running. The script counts all running Lima hostagents against the cap
  of two after the pilot starts. Between admission and boot, other
  launchers could still claim ports or launch guests. Leave VM starts,
  autostart activity and port changes paused for the pilot. There is no
  host-wide reservation protocol across independent stores. The count
  assumes Homebox and stock Lima hostagents are the Ubuntu VM launchers on
  this host. Include other hypervisors in the manual headroom check.
- Use an owner account whose credential files and directories already have
  private access modes. The script checks a private canary and passes no
  owner secrets, agent socket or private client key to the worker. Discretionary
  access controls still allow the worker to read host files made public by
  their owners. The public image staging directory is readable by local
  accounts while the pilot runs and contains no owner data or private keys.

After approval the lead can invoke the single script using the private
password prompt. From `spikes/macos-vm-user/`, `sudo /bin/sh pilot.sh`
uses the containing checkout, Homebrew Lima and Go under `/opt/homebrew`,
and the owner's Volta Node shim. For different tools or additional stores,
substitute the four reviewed paths and append the store roots.

```sh
sudo /bin/sh /absolute/checkout/spikes/macos-vm-user/pilot.sh \
  /absolute/checkout /absolute/lima-prefix /absolute/go /absolute/node
```

The script boots one loopback-only guest named `user-vz`, checks the worker
launch and then stops and restarts the same VM via a transient system
LaunchDaemon. Both contexts must pass doctor, direct pinned SSH, worker
file and process ownership, and loopback listener checks. After the first
boot the script compares the initial pins against guest public keys and
checks that an empty pins file is refused. The system-domain run uses the
original pins. It does not simulate a host reboot before login.

The owner-only run summary under
`~/projects/sandbox/tickets/macos-vm-user/pilot/` records passed milestones,
the first failed stage and whether cleanup completed. It omits raw guest
output, keys, hostnames and addresses. Cleanup runs on exit and on HUP,
INT or TERM. It unloads the pilot job, removes the pilot VM through
Homebox and clears state as its owning UID. It preserves ambiguous records
or active resources for inspection. Do not retry over a retained pilot
directory or account until the lead has reconciled it. A forced kill,
power loss or failed Directory Services or launchd operation can require
manual cleanup. A stock VZ failure in the system context is a pilot result.
Keep the confinement and account restrictions in place.

## macOS guests later

Homebox sets `video.display: default` for macOS guests. Stock Lima 2.3.0
couples a guest graphics device to a host viewer. `--tty=false` leaves the
viewer request in place, and `video.display: none` removes the guest
graphics device, too. An upstream option to keep graphics while omitting
the host viewer would avoid maintaining a fork and preserve the existing
guest configuration. Get the owner's approval before contacting Lima.

Use the Ubuntu LaunchDaemon comparison first to learn whether a confined
VZ guest starts from the system domain without a worker GUI session.
That result does not establish macOS guest behavior. Once the owner
approves a separate macOS experiment, check whether the stock macOS
guest can start under a system LaunchDaemon with no GUI session and
whether the viewer request fails or blocks boot. Another option is an
owner-approved window while they are away, with the stock viewer
permitted. That can verify the dedicated UID using the standard macOS
guest path. A headless or pre-login boot remains a separate check.
