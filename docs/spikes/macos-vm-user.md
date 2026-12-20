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

Clone only this public cache entry onto the same APFS volume, with the
owner reading the source and the worker receiving its own private copy.
macOS `cp -c` tries a clone and can silently fall back to a full copy.
The commands use macOS `clonefile(2)` directly for the large files and
fail if cloning is unavailable. The clone preserves their modification
times so Lima can reuse the raw conversion. Stock Lima still stages its
instance disk. Its [downloader](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/downloader/downloader.go)
uses [a clone with a byte-copy fallback on Darwin](https://github.com/containerd/continuity/blob/v0.5.0/fs/copy_darwin.go)
when the volume cannot clone or the paths cross volumes. Keep the worker
cache and Lima store on the same APFS volume. The strict clone checks
support before starting Lima, whose fallback has no macOS warning.
Expect a cache hit and a sparse 20 GiB guest disk. Watch the create/provision
log and host free space. Stop the pilot on a cache miss, conversion or
unexpected growth.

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

## Commands for the approval request

This is a proposed one-account, one-guest experiment. Wait for the owner's
approval and a quiet window. Leave existing workloads and installations in
place. Use a reviewed, worker-readable tool prefix at
`/private/var/hbv-lane4-tools` with `bin/box`, the stock signed
`bin/limactl` 2.3.0 and its matching `share/lima` tree. The prefix and
its parent paths must be trusted and unwritable by the worker. The owner
uses the installed command-line compiler for a tiny clone-only helper.

Run on Apple silicon in one `/bin/sh` session, stopping on any failure.
The numeric ID and port index below are proposals subject to collision
checks. Confirm room for the VM's CPU and memory allocation in the
agreed window. Postpone if the host is busy.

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
disk_gib=20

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
check_space() {
  /bin/df -k /private/var | /usr/bin/awk -v gib="$1" 'NR==2 { ok=($4 >= gib * 1024 * 1024) }
    END { exit !ok }'
}
check_space "$disk_gib"
/usr/bin/sw_vers -productVersion
test "$(/usr/bin/uname -m)" = arm64
/usr/bin/xcode-select -p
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
test "$(as_worker "$tools/bin/limactl" --version)" = "limactl version 2.3.0"
```

Inspect group membership and the local account record. It must have no
password authentication, login shell, admin membership, SSH authorized
keys, or owner account data. Confirm the UID cannot read an owner-only
dummy file before provisioning.

### One confined guest

Set `repo` to the reviewed checkout used to build the pilot `box`.
Derive the cache key from its Ubuntu profile. Clone from the owner session
into private staging, verify the downloaded payload against the profile
and the trusted raw conversion against its recorded digest, then move the
staged cache into the worker home. Review the matched cache entry before
starting. If any required file is absent or clone verification fails,
stop there. The throwaway SSH key stays with the owner. Only its public half is
installed for the worker.

```sh
repo=/absolute/path/to/reviewed/homebox
profile="$repo/guest/ubuntu/profile.yaml"
url=$(/usr/bin/awk '/url:/ && /arm64/ { print $2; exit }' "$profile")
digest=$(/usr/bin/awk '/url:/ && /arm64/ { getline; sub(/^sha256:/, "", $2); print $2; exit }' "$profile")
test -n "$url"
test "${#digest}" -eq 64
cache_key=$(printf '%s' "$url" | /usr/bin/shasum -a 256 | /usr/bin/cut -d ' ' -f 1)
cache_path="Caches/lima/download/by-url-sha256/$cache_key"
source_cache="$HOME/Library/$cache_path"
client_dir=$(mktemp -d "$HOME/.hb-XXXXXX")
test "$(/usr/bin/stat -f %d "$client_dir")" = "$(/usr/bin/stat -f %d "$pilot")"
staged_cache="$client_dir/Library/$cache_path"
mkdir -p "$staged_cache/imgconv"

/usr/bin/clang -x c -o "$client_dir/clone-file" - <<'EOF_C'
#include <stdio.h>
#include <sys/clonefile.h>

int main(int argc, char *argv[]) {
    if (argc != 3) return 2;
    if (clonefile(argv[1], argv[2], CLONE_NOFOLLOW) == 0) return 0;
    perror("clonefile");
    return 1;
}
EOF_C
for file in data imgconv/raw; do
  test -f "$source_cache/$file"
  test ! -L "$source_cache/$file"
  "$client_dir/clone-file" "$source_cache/$file" "$staged_cache/$file"
  chmod 0600 "$staged_cache/$file"
done
for file in url time type sha256.digest imgconv/raw.digest; do
  test -f "$source_cache/$file"
  test ! -L "$source_cache/$file"
  /bin/cp "$source_cache/$file" "$staged_cache/$file"
done
test "$(cat "$staged_cache/url")" = "$url"
test "$(cat "$staged_cache/sha256.digest")" = "sha256:$digest"
printf '%s  %s\n' "$digest" "$staged_cache/data" | /usr/bin/shasum -a 256 -c -
raw_digest=$(cat "$staged_cache/imgconv/raw.digest")
printf '%s  %s\n' "${raw_digest#sha256:}" "$staged_cache/imgconv/raw" | /usr/bin/shasum -a 256 -c -
test "$(/usr/bin/stat -f %m "$staged_cache/data")" -le "$(/usr/bin/stat -f %m "$staged_cache/imgconv/raw")"
sudo /usr/sbin/chown -R "$worker:$worker" "$client_dir/Library"
sudo /bin/mv "$client_dir/Library" "$worker_home/Library"
as_worker /usr/bin/test -r "$worker_home/Library/$cache_path/data"

printf 'owner-only fixture\n' >"$client_dir/private-fixture"
as_worker /bin/sh -c 'test ! -r "$1"' fixture "$client_dir/private-fixture"
/usr/bin/ssh-keygen -q -t ed25519 -N '' -C hbvtest -f "$client_dir/client"
sudo /usr/bin/install -o root -g wheel -m 0644 \
  "$client_dir/client.pub" "$pilot/client.pub"
as_worker "$tools/bin/box" host init --no-lan --authorized-key "$pilot/client.pub"
check_space "$disk_gib"
as_worker "$tools/bin/box" new "$guest" --profile ubuntu --force-provision \
  --cpus 2 --memory 4 --disk "$disk_gib"
as_worker "$tools/bin/box" doctor "$guest"
test "$(as_worker "$tools/bin/box" ssh "$guest" -- /usr/bin/uname -s)" = Linux
test "$(as_worker "$tools/bin/box" ssh "$guest" -- /usr/bin/id -un)" = "$worker"
as_worker "$tools/bin/box" ssh-config --known-hosts >"$client_dir/known_hosts"

connect_guest() {
  /usr/bin/ssh -4 -F /dev/null -a -x -T -o BatchMode=yes -o IdentitiesOnly=yes \
    -o IdentityAgent=none -o StrictHostKeyChecking=yes -o UpdateHostKeys=no \
    -o GlobalKnownHostsFile=none -o "UserKnownHostsFile=${1:-$client_dir/known_hosts}" \
    -o "HostKeyAlias=homebox-$guest" -i "$client_dir/client" \
    -p "$((2200 + index))" "$worker@127.0.0.1" /usr/bin/uname -s
}
test "$(connect_guest)" = Linux
if connect_guest /dev/null 2>"$client_dir/unpinned.err"; then exit 1; fi
/usr/bin/grep -F 'Host key verification failed' "$client_dir/unpinned.err"
```

Both paths must report `Linux`, and `box ssh` must use the worker-named
guest account. Compare the exported public pins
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
check_space 10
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
  "$client_dir/known_hosts" "$client_dir/unpinned.err" "$client_dir/pilot.plist" \
  "$client_dir/clone-file"
/bin/rmdir "$client_dir"
```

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
