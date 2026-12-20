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

Homebox currently renders `video.display: default` for macOS guests. Lima
2.3.0 maps that to a guest graphics device **and** a host viewer. `limactl start
--tty=false` skips the interactive CLI and still requests the viewer.
`video.display: none` also removes the guest graphics device, which would
change the VM configuration under test. For this pilot, use an isolated
Lima 2.3.0 build that advertises `CanRunGUI: false` for Darwin guests
while leaving `attachDisplay` and installer configuration unchanged. Continue
to use Homebox's normal confined start. Review the hostagent and installer
paths for GUI calls before using that build. Use no Rosetta, Xcode layer,
host mounts, GUI login, or viewer. A stock `box new --profile macos` is
unsuitable for this pilot. See [Homebox's config](../../internal/vm/lima/config.go),
[Lima's start path](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/instance/start.go),
[hostagent](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/hostagent/hostagent.go)
and [VZ configuration](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vm_darwin.go).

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

## Commands for the approval request

The following is a proposed one-account, one-guest experiment. Use a
reviewed, service-account-readable tool prefix at
`/private/var/hbv-lane4-tools` with `bin/box`, the headless `bin/limactl`,
and Lima's accompanying `share/lima` tree. Its files and path components
must be trusted and unwritable by the worker. The controlled build must
retain Lima's VZ entitlement and match the intended revision. Keep the
normal installation and executable paths for existing jobs in place.

Run on Apple silicon during an exclusive window with zero running VMs,
an unused service UID and GID, and enough space for the signed restore
download, the disk and the 10 GiB Homebox floor. Budget at least 85 GiB
of free space for this fresh-install pilot. Use /bin/sh, and stop at any
failed command. The proposed numeric ID and index below are examples
subject to the collision checks.

### Preflight and account creation

```sh
set -eu
umask 077
worker=hbvtest
account_id=499
pilot=/private/var/hbv-lane4
worker_home="$pilot/home"
tools=/private/var/hbv-lane4-tools
label=com.homebox.spike.hbvtest
guest=user-vz
index=99

check_unused() {
  match=$(/usr/bin/dscacheutil -q "$@")
  test -z "$match"
}
check_unused user -a name "$worker"
check_unused user -a uid "$account_id"
check_unused group -a name "$worker"
check_unused group -a gid "$account_id"
test ! -e "$pilot"
test ! -L "$pilot"
test -x "$tools/bin/box"
test -x "$tools/bin/limactl"
/usr/bin/codesign --verify --strict "$tools/bin/limactl"
/usr/bin/df -g /private/var
/usr/bin/sw_vers -productVersion
/usr/bin/uname -m
/usr/bin/ps -axo comm= | /usr/bin/awk '
  $0 ~ "(^|/)(limactl|lima-driver-[^/]*|qemu-system-[^/]*)$|Virtualization[.]VirtualMachine" { found=1 }
  END { exit found }'
```

Inspect the tool signature and entitlement locally. Confirm the proposed
index is unreserved in all Homebox stores on this host and that no other
launcher can race the pilot. Check that `sudo launchctl print "system/$label"`
reports an absent service and that no installed LaunchDaemon uses that
label. After approval, check host-wide TCP listeners. The loopback SSH,
published SSH and HTTP range all use the index from
[the port allocator](../../internal/state/ports.go).

```sh
listeners=$(sudo /usr/sbin/lsof -nP -iTCP -sTCP:LISTEN -Fn)
printf '%s\n' "$listeners" | /usr/bin/awk -v vm_index="$index" '
  /^n/ {
    sub(/^.*:/, "")
    first = 10000 + 100 * vm_index
    port = $0 + 0
    if (port == 2200 + vm_index || port == 32200 + vm_index ||
        (port >= first && port < first + 100)) collision=1
  }
  END { exit collision }'

sudo /bin/mkdir -m 0755 "$pilot"
sudo /usr/bin/dscl . -create "/Groups/$worker" PrimaryGroupID "$account_id"
sudo /usr/bin/dscl . -create "/Users/$worker" UniqueID "$account_id"
sudo /usr/bin/dscl . -create "/Users/$worker" PrimaryGroupID "$account_id"
sudo /usr/bin/dscl . -create "/Users/$worker" GeneratedUID "$(/usr/bin/uuidgen)"
sudo /usr/bin/dscl . -create "/Users/$worker" RealName "Homebox VZ pilot"
sudo /usr/bin/dscl . -create "/Users/$worker" UserShell /sbin/nologin
sudo /usr/bin/dscl . -create "/Users/$worker" Password '*'
sudo /usr/bin/dscl . -create "/Users/$worker" IsHidden 1
sudo /usr/bin/dscl . -create "/Users/$worker" NFSHomeDirectory "$worker_home"
sudo /usr/bin/install -d -o "$worker" -g "$worker" -m 0700 \
  "$worker_home" "$worker_home/tmp" "$worker_home/state"

as_worker() {
  sudo -u "$worker" /usr/bin/env -i -C / \
    HOME="$worker_home" USER="$worker" LOGNAME="$worker" TMPDIR="$worker_home/tmp" \
    HOMEBOX_HOME="$worker_home/state" HOMEBOX_FIRST_INDEX="$index" \
    PATH="$tools/bin:/usr/bin:/bin:/usr/sbin:/sbin" "$@"
}
as_worker /usr/bin/id
test "$(as_worker /usr/bin/id -u)" = "$account_id"
test "$(as_worker /usr/bin/id -g)" = "$account_id"
case " $(as_worker /usr/bin/id -Gn) " in *" admin "*) exit 1 ;; esac
as_worker "$tools/bin/limactl" --version
```

Inspect group membership and the local account record. It must have no
password authentication, login shell, admin membership, SSH authorized
keys, or owner account data. Confirm the UID cannot read an owner-only
dummy file before provisioning.

### One confined guest

Use a fresh installer boot in this store. A managed macOS checkpoint cannot
be imported or copied through the CLI, and rebuilding it performs an extra
validation boot. This experiment uses `--force-provision` to avoid that
second VM. Create the disposable client key as the owner and place only its
public half in the worker-readable pilot directory.

```sh
client_dir=$(mktemp -d "$HOME/.hb-XXXXXX")
printf 'owner-only fixture\n' >"$client_dir/private-fixture"
as_worker /bin/sh -c 'test ! -r "$1"' fixture "$client_dir/private-fixture"
/usr/bin/ssh-keygen -q -t ed25519 -N '' -C hbvtest -f "$client_dir/client"
sudo /usr/bin/install -o root -g wheel -m 0644 \
  "$client_dir/client.pub" "$pilot/client.pub"
as_worker "$tools/bin/box" host init --no-lan --authorized-key "$pilot/client.pub"
as_worker "$tools/bin/box" new "$guest" --profile macos --force-provision \
  --cpus 4 --memory 8 --disk 50
as_worker "$tools/bin/box" doctor "$guest"
as_worker "$tools/bin/box" ssh "$guest" -- /usr/bin/uname -s
as_worker "$tools/bin/box" ssh-config --known-hosts >"$client_dir/known_hosts"

connect_guest() {
  /usr/bin/ssh -4 -F /dev/null -a -x -T -o BatchMode=yes -o IdentitiesOnly=yes \
    -o IdentityAgent=none -o StrictHostKeyChecking=yes -o UpdateHostKeys=no \
    -o GlobalKnownHostsFile=none -o "UserKnownHostsFile=${1:-$client_dir/known_hosts}" \
    -o "HostKeyAlias=homebox-$guest" -i "$client_dir/client" \
    -p "$((2200 + index))" "$worker@127.0.0.1" /usr/bin/uname -s
}
connect_guest
if connect_guest /dev/null; then exit 1; fi
```

Both SSH commands should report `Darwin`. Compare the exported public pins
with the guest host public keys collected through `box ssh`. The connection
with an empty pins file should report a host-key verification failure. Confirm that
doctor passes the gateway, egress, Seatbelt and SSH-listener checks, subject
to its documented ICMP skip. Check the driver and gateway UID from their
private PID files, and the Virtualization process UID using the exact disk
descriptor match in [host usage](../../internal/hostinfo/virtualization_darwin.go).
Inspect file ownership and modes and verify only loopback listeners for all
selected ports. Record sanitized facts and the first failure if there is one.

### System launchd comparison

Once the UID test passes, stop the **same** guest and start it in the system
domain. This tests the worker without a worker login session. A boot before
anyone logs into the Mac remains a separate owner-attended check.

```sh
as_worker "$tools/bin/box" stop "$guest"
cat >"$client_dir/pilot.plist" <<EOF_PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>Label</key><string>$label</string>
  <key>UserName</key><string>$worker</string>
  <key>GroupName</key><string>$worker</string>
  <key>WorkingDirectory</key><string>/</string>
  <key>ProgramArguments</key><array>
    <string>/usr/bin/env</string><string>-i</string>
    <string>HOME=$worker_home</string><string>USER=$worker</string>
    <string>LOGNAME=$worker</string><string>TMPDIR=$worker_home/tmp</string>
    <string>HOMEBOX_HOME=$worker_home/state</string>
    <string>PATH=$tools/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
    <string>$tools/bin/box</string><string>start</string><string>$guest</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>AbandonProcessGroup</key><true/>
</dict></plist>
EOF_PLIST
/usr/bin/plutil -lint "$client_dir/pilot.plist"
sudo /usr/bin/install -o root -g wheel -m 0644 "$client_dir/pilot.plist" "$pilot/job.plist"
sudo /bin/launchctl bootstrap system "$pilot/job.plist"
sudo /bin/launchctl print "system/$label"
```

Wait for the job to exit successfully, then rerun `connect_guest` with the
original pins and repeat the owner, gateway and relay checks. This job is
loaded from the scratch path for the session. No persistent boot job is
installed. If the system start fails, inspect the job status and private
worker logs. Keep the guest stopped while gathering evidence.

### Cleanup

Remove only the pilot guest, the loaded pilot job, its local account and
group, and their scratch artifacts. For a failed or interrupted run, first
verify the identity of every artifact created so far. Never remove a
pre-existing record or directory. If a guest was created, use the worker's
normal lifecycle to stop and remove it. If the job was loaded, unload it
after the guest stops, then confirm its service label is absent.

```sh
as_worker "$tools/bin/box" stop "$guest"
sudo /bin/launchctl bootout "system/$label"  # only if the pilot job was loaded
as_worker "$tools/bin/box" rm -f "$guest"
as_worker "$tools/bin/box" ls
```

Before deleting state, verify no processes remain under the recorded UID,
no Virtualization process retains the scratch disk, no scratch disks are
mounted, and the selected listeners are gone. Stop cleanup if anything is
still active. Run the following only for the pilot paths and directory-service
records confirmed above. Delete the worker's writable files at its own UID
and stay on the scratch filesystem. Confirm the name and numeric IDs are
absent from Directory Services and the pilot root is gone.

```sh
as_worker /usr/bin/find -x "$worker_home" -mindepth 1 -delete
sudo /bin/rmdir "$worker_home"
sudo /bin/rm -f "$pilot/job.plist" "$pilot/client.pub"
sudo /bin/rmdir "$pilot"
sudo /usr/bin/dscl . -delete "/Users/$worker"
sudo /usr/bin/dscl . -delete "/Groups/$worker"
/bin/rm -f "$client_dir/private-fixture" "$client_dir/client" "$client_dir/client.pub" \
  "$client_dir/known_hosts" "$client_dir/pilot.plist"
/bin/rmdir "$client_dir"
```
