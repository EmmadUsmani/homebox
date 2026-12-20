#!/bin/sh
# shellcheck disable=SC2016
# Review with docs/spikes/macos-vm-user.md before invoking via sudo.
set -eu
umask 077
export PATH=/usr/bin:/bin:/usr/sbin:/sbin

fail() { printf 'Pilot stopped at %s\n' "$stage" >&2; exit 1; }

stage=invocation
[ "$(/usr/bin/id -u)" = 0 ] || fail
case ${SUDO_UID:-} in ''|0|*[!0-9]*) fail ;; esac
case ${SUDO_USER:-} in ''|root|*[!a-zA-Z0-9_-]*) fail ;; esac
owner=$SUDO_USER
[ "$(id -u "$owner")" = "$SUDO_UID" ] || fail
owner_home=$(dscl . -read "/Users/$owner" NFSHomeDirectory | sed 's/^NFSHomeDirectory: //')
case "$owner_home" in /Users/*) ;; *) fail ;; esac
if [ "$#" -eq 0 ]; then
    repo=$(cd "$(dirname "$0")/../.." && pwd -P)
    lima_prefix=/opt/homebrew/opt/lima
    go=/opt/homebrew/bin/go
    node="$owner_home/.volta/bin/node"
else
    [ "$#" -ge 4 ] || fail
    repo=$1 lima_prefix=$2 go=$3 node=$4
    shift 4
fi
cd /
for path in "$repo" "$lima_prefix" "$go" "$node" "$@"; do
    case "$path" in /*) ;; *) fail ;; esac
done

as_owner() {
    sudo -n -u "$owner" /usr/bin/env -i HOME="$owner_home" USER="$owner" LOGNAME="$owner" PATH="$PATH" "$@"
}

as_worker() {
    sudo -n -u "$worker" /usr/bin/env -i HOME="$worker_home" USER="$worker" LOGNAME="$worker" \
        TMPDIR="$worker_home/tmp" HOMEBOX_HOME="$state" HOMEBOX_FIRST_INDEX="$index" \
        PATH="$stage_dir/bin:$PATH" "$@" </dev/null
}

record_id() {
    dscl . -read "$1" GeneratedUID 2>/dev/null | sed -n 's/^GeneratedUID: //p'
}

record_absent() {
    names=$(dscl . -list "$1") || return 1
    ! printf '%s\n' "$names" | grep -Fxq "$worker"
}

# Only fixed children in a root-owned directory are touched as root.
cleanup() {
    result=$?
    trap '' HUP INT TERM
    trap - EXIT
    set +e
    clean=yes
    if [ -n "$pilot" ]; then
        if [ "$job_attempted" = yes ]; then
            if loaded_job=$(launchctl print "system/$label" 2>/dev/null); then
                if printf '%s\n' "$loaded_job" | awk -v plist="$pilot/job.plist" '
                    $1=="path" && $2=="=" && $3==plist {found=1} END {exit !found}'; then
                    launchctl bootout "system/$label" >/dev/null 2>&1 || clean=no
                else
                    clean=no
                fi
            fi
            if launchctl print "system/$label" >/dev/null 2>&1; then clean=no; fi
        fi
        if [ "$guest_attempted" = yes ] && [ "$clean" = yes ]; then
            if [ "$(record_id "$user_record")" = "$user_uuid" ] &&
                [ "$(id -u "$worker" 2>/dev/null)" = "$worker_id" ]; then
                if as_worker test -f "$state/boxes/$guest/box.json"; then
                    as_worker /usr/bin/timeout -k 10 120 "$box" stop "$guest" >/dev/null 2>&1 || :
                    as_worker /usr/bin/timeout -k 10 120 "$box" rm -f "$guest" >/dev/null 2>&1 || clean=no
                fi
            else
                clean=no
            fi
        fi
        if [ -n "$worker_id" ]; then
            processes=$(ps -axo uid=) || clean=no
            if printf '%s\n' "$processes" | awk -v uid="$worker_id" '$1==uid { found=1 } END {exit !found}'; then
                clean=no
            fi
            open_files=$(lsof -nP -Fn 2>/dev/null) || clean=no
            mounts=$(mount) || clean=no
            case "$open_files$mounts" in *"$pilot/"*) clean=no ;; esac
        fi
        if [ "$clean" = yes ] && [ -d "$worker_home" ]; then
            if [ -L "$worker_home" ]; then
                clean=no
            elif [ "$(stat -f %u "$worker_home")" = 0 ]; then
                rmdir "$worker_home" || clean=no
            elif [ "$(record_id "$user_record")" = "$user_uuid" ] &&
                [ "$(id -u "$worker" 2>/dev/null)" = "$worker_id" ] &&
                [ "$(stat -f %u "$worker_home")" = "$worker_id" ]; then
                as_worker find -x "$worker_home" -type d -exec chmod u+rwx {} + &&
                    as_worker find -x "$worker_home" -mindepth 1 -delete &&
                    rmdir "$worker_home" || clean=no
            else
                clean=no
            fi
        fi
        if [ "$clean" = yes ] && [ "$user_attempted" = yes ]; then
            if [ "$(record_id "$user_record")" = "$user_uuid" ]; then
                dscl . -delete "$user_record" || clean=no
            fi
            record_absent /Users || clean=no
        fi
        if [ "$clean" = yes ] && [ "$group_attempted" = yes ]; then
            if [ "$(record_id "$group_record")" = "$group_uuid" ]; then
                dscl . -delete "$group_record" || clean=no
            fi
            record_absent /Groups || clean=no
        fi
        for dir in "$owner_private" "$stage_dir"; do
            if [ -d "$dir" ] && [ ! -L "$dir" ]; then
                if [ "$(stat -f %u "$dir")" = "$SUDO_UID" ]; then
                    as_owner find -x "$dir" -type d -exec chmod u+rwx {} + &&
                        as_owner find -x "$dir" -mindepth 1 -delete || clean=no
                fi
                rmdir "$dir" || clean=no
            fi
        done
        if [ "$clean" = yes ]; then
            rm -f "$pilot/job.plist"
            rmdir "$pilot" || clean=no
        fi
    fi
    if [ "$clean" != yes ]; then
        printf 'Cleanup needs inspection. Pilot directory: %s\n' "$pilot" >&2
        [ "$result" -ne 0 ] || result=1
    fi
    if [ -n "$evidence" ]; then
        printf 'last stage: %s\nexit: %s\ncleanup complete: %s\n' "$stage" "$result" "$clean" |
            as_owner /bin/sh -c 'cat >>"$1/summary.txt"' evidence "$evidence" || result=1
    fi
    [ "$result" -eq 0 ] || printf 'Pilot failed at %s (exit %s).\n' "$stage" "$result" >&2
    exit "$result"
}

note() {
    printf '%s\n' "$1" | as_owner /bin/sh -c 'cat >>"$1/summary.txt"' evidence "$evidence"
}

space() {
    df -k /private/var | awk -v gib="$1" 'NR==2 {ok=($4>=gib*1024*1024)} END {exit !ok}'
}

# lsof exits 1 with no matches.
sockets() {
    status=0
    LC_ALL=C lsof -nP -iTCP -sTCP:LISTEN -Fupn || status=$?
    [ "$status" -le 1 ] || return 1
    status=0
    LC_ALL=C lsof -nP -iUDP -Fupn || status=$?
    [ "$status" -le 1 ]
}

inventory() {
    printf '%s\n' "$listeners" | as_owner "$node" -e '
const fs = require("node:fs");
const path = require("node:path");
const [candidate, ...supplied] = process.argv.slice(1);
const home = process.env.HOME;
const roots = [path.join(home, ".homebox"), ...supplied];
for (const name of fs.readdirSync(home)) {
    if (name.startsWith(".hb-")) {
        const dir = path.join(home, name);
        if (!fs.lstatSync(dir).isDirectory()) continue;
        roots.push(dir, path.join(dir, "state"));
    }
}
const busy = new Set();
for (const line of fs.readFileSync(0, "utf8").split("\n")) {
    if (!line.startsWith("n")) continue;
    const match = line.split("->")[0].match(/:(\d+)$/);
    if (match) busy.add(Number(match[1]));
}
const reserved = new Set();
const valid = (value, max) => Number.isInteger(value) && value >= 1 && value <= max;
for (const root of new Set(roots)) {
    const boxes = path.join(root, "boxes");
    let names;
    try { names = fs.readdirSync(boxes); }
    catch (error) {
        if (error.code !== "ENOENT" || (supplied.includes(root) && !fs.existsSync(root))) throw error;
        continue;
    }
    for (const name of names) {
        const dir = path.join(boxes, name);
        if (!fs.statSync(dir).isDirectory()) continue;
        let box;
        try { box = JSON.parse(fs.readFileSync(path.join(dir, "box.json"), "utf8")); }
        catch (error) { if (error.code === "ENOENT") continue; throw error; }
        if (box.name !== name || !valid(box.index, 99) || !valid(box.ssh_port, 65535)) {
            throw Error("invalid store record");
        }
        reserved.add(box.index);
        busy.add(box.ssh_port);
        for (const forward of box.forwards ?? []) {
            if (!valid(forward.HostPort, 65535)) throw Error("invalid saved HostPort");
            busy.add(forward.HostPort);
        }
    }
}
const available = index => {
    if (reserved.has(index)) return false;
    const ports = [2200, 32200, 23000, 23100].map(base => base + index);
    for (let offset = 0; offset < 100; offset++) ports.push(10000 + 100 * index + offset);
    return ports.every(port => !busy.has(port));
};
const selected = candidate ? Number(candidate) :
    Array.from({length: 99}, (_, offset) => 99 - offset).find(available);
if (!selected || !available(selected)) process.exit(1);
console.log(selected);
' "$index" "$@" 2>/dev/null
}

admit() {
    space 20 || fail
    # Count all Lima hostagents, including guests from stores outside the inventory.
    processes=$(ps -axww -o comm= -o args=)
    count=$(printf '%s\n' "$processes" | awk '$2 ~ /(^|\/)limactl$/ && / hostagent / { count++ } END {print count+0}')
    note "$stage: other Lima guests $count"
    [ "$count" -le 1 ] || fail
    listeners=$(sockets)
    index=$(inventory "$@")
    note "$stage: index $index, free KiB $(df -k /private/var | awk 'NR==2 {print $4}')"
}

check_uid() {
    pid=$(as_worker cat "$1")
    case "$pid" in ''|*[!0-9]*) fail ;; esac
    row=$(ps -p "$pid" -o uid= -o comm=)
    printf '%s\n' "$row" | awk -v uid="$worker_id" -v exe="$2" '
        $1 == uid && $2 == exe {ok=1} END {exit !ok}'
}

connect_guest() {
    as_owner /usr/bin/ssh -4 -F /dev/null -a -x -T -o BatchMode=yes -o ConnectTimeout=10 \
        -o IdentitiesOnly=yes -o IdentityAgent=none -o StrictHostKeyChecking=yes -o UpdateHostKeys=no \
        -o GlobalKnownHostsFile=none -o "UserKnownHostsFile=$1" -o "HostKeyAlias=homebox-$guest" \
        -i "$owner_private/client" -p "$((2200 + index))" "$worker@127.0.0.1" /usr/bin/uname -s
}

verify_guest() {
    stage="$1-doctor"
    as_worker /usr/bin/timeout -k 10 300 "$box" doctor "$guest" >/dev/null 2>&1
    stage="$1-pinned-ssh"
    [ "$(connect_guest "$owner_private/known_hosts" 2>/dev/null)" = Linux ] || fail
    stage="$1-process-ownership"
    check_uid "$runtime/ha.pid" "$stage_dir/bin/limactl"
    check_uid "$state/boxes/$guest/run/vmnet.pid" "$box"
    # Query global descriptors by exact path and inode, without root traversing worker files.
    disk_inode=$(as_worker stat -f %i "$runtime/disk")
    disk_device=$(printf '0x%x' "$(as_worker stat -f %d "$runtime/disk")")
    descriptors=$(LC_ALL=C lsof -nP -c com.apple.Virtualization -FcufDin 2>/dev/null)
    printf '%s\n' "$descriptors" | awk -v disk="$runtime/disk" -v inode="$disk_inode" \
        -v device="$disk_device" -v uid="$worker_id" '
        /^p/ {command=user=""}
        /^c/ {command=substr($0,2)}
        /^u/ {user=substr($0,2)}
        /^f/ {fileinode=filedevice=""; descriptor=substr($0,2)}
        /^D/ {filedevice=substr($0,2)}
        /^i/ {fileinode=substr($0,2)}
        /^n/ && substr($0,2)==disk && command=="com.apple.Virtualization.VirtualMachine" &&
            descriptor ~ /^[0-9]+$/ && fileinode==inode && filedevice==device {
                if (user==uid) found=1; else bad=1
            }
        END {exit !(found && !bad)}'
    stage="$1-file-ownership"
    # The gateway unlinks net.sock on accept. Check its private directory instead.
    for file in "$worker_home" "$runtime/disk" \
        "$state/boxes/$guest/box.json" "$state/boxes/$guest/run" \
        "$state/lima/_config/user" "$runtime/ha.stderr.log"; do
        metadata=$(as_worker stat -f '%u %Sp' "$file")
        [ "${metadata%% *}" = "$worker_id" ] || fail
    done
    [ "$(as_worker stat -f %Sp "$state/boxes/$guest/run")" = drwx------ ] || fail
    [ "$(as_worker stat -f %Sp "$worker_home")" = drwx------ ] || fail
    [ "$(as_worker stat -f %Sp "$state/lima/_config/user")" = -rw------- ] || fail
    [ "$(as_worker stat -f %Sp "$runtime/disk")" = -rw------- ] || fail
    stage="$1-listeners"
    listeners=$(sockets)
    printf '%s\n' "$listeners" | awk -v idx="$index" -v uid="$worker_id" '
        /^u/ {owner=substr($0,2)}
        /^n/ {
            endpoint=substr($0,2)
            sub(/->.*/, "", endpoint)
            port=endpoint
            sub(/^.*:/, "", port)
            port+=0
            first=10000+100*idx
            if (port==2200+idx || port==32200+idx || port==23000+idx ||
                port==23100+idx || (port>=first && port<first+100)) {
                if (owner!=uid || endpoint!="127.0.0.1:" port) bad=1
                if (port==2200+idx) relay=1
                if (port==32200+idx) driver=1
            }
        }
        END {exit !(relay && driver && !bad)}'
}

pilot='' evidence='' worker_id='' worker_home='' owner_private='' stage_dir='' index=''
job_attempted=no guest_attempted=no user_attempted=no group_attempted=no
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

stage=host-preflight
evidence=$(as_owner /bin/sh -eu -c '
    umask 077
    folder="$HOME/projects/sandbox/tickets/macos-vm-user/pilot"
    mkdir -p "$folder"
    mktemp -d "$folder/run.XXXXXX"
')
[ "$(uname -s):$(uname -m)" = Darwin:arm64 ] || fail
[ -x /usr/bin/timeout ] && [ -x /usr/bin/sandbox-exec ] || fail
as_owner /usr/bin/xcode-select -p >/dev/null
space 20 || fail
admit "$@"

stage=staging
pilot=$(mktemp -d /private/var/hbp.XXXXXX)
suffix=$(printf '%s' "${pilot##*.}" | tr '[:upper:]' '[:lower:]')
worker="hbvp$suffix"
guest=user-vz
label="com.homebox.spike.$worker"
worker_home="$pilot/w"
owner_private="$pilot/p"
stage_dir="$pilot/s"
state="$worker_home/state"
runtime="$state/lima/$guest"
box="$stage_dir/bin/box"
user_record="/Users/$worker"
group_record="/Groups/$worker"
mkdir "$worker_home" "$owner_private" "$stage_dir"
chown "$SUDO_UID" "$owner_private" "$stage_dir"
chmod 0711 "$pilot"
note 'Apple silicon, stock Lima 2.3.0, Ubuntu VZ, 2 vCPU, 4 GiB RAM, 20 GiB logical disk'

as_owner /bin/sh -eu -s -- "$repo" "$lima_prefix" "$go" "$stage_dir" "$owner_private" "$node" <<'OWNER'
umask 077
repo=$1 lima=$2 go=$3 shared=$4 private=$5 node=$6
cd "$repo"
mkdir -p "$shared/bin" "$shared/share"
cp -L "$lima/bin/limactl" "$shared/bin/limactl"
cp -RL "$lima/share/lima" "$shared/share/"
codesign --verify --strict "$shared/bin/limactl"
codesign -d --entitlements :- "$shared/bin/limactl" >"$private/entitlements" 2>/dev/null
[ "$(/usr/libexec/PlistBuddy -c "Print :com.apple.security.virtualization" "$private/entitlements")" = true ]
[ "$("$shared/bin/limactl" --version)" = 'limactl version 2.3.0' ]

clang -x c -o "$shared/bin/clone" - <<'C'
#include <stdio.h>
#include <sys/clonefile.h>

int main(int argc, char **argv) {
    if (argc != 3) return 2;
    if (clonefile(argv[1], argv[2], CLONE_NOFOLLOW | CLONE_NOOWNERCOPY) == 0) return 0;
    perror("clonefile");
    return 1;
}
C
url=$(awk '/url:/ && /arm64/ {print $2; exit}' guest/ubuntu/profile.yaml)
digest=$(awk '/url:/ && /arm64/ {getline; sub(/^sha256:/,"",$2); print $2; exit}' guest/ubuntu/profile.yaml)
[ "${#digest}" -eq 64 ] && [ -n "$url" ]
key=$(printf '%s' "$url" | shasum -a 256 | cut -d ' ' -f 1)
source="$HOME/Library/Caches/lima/download/by-url-sha256/$key"
cache="$shared/cache"
mkdir -p "$cache/imgconv"
for file in data imgconv/raw; do
    [ -f "$source/$file" ] && [ ! -L "$source/$file" ] || exit 1
    "$shared/bin/clone" "$source/$file" "$cache/$file"
done
for file in url time type sha256.digest imgconv/raw.digest; do
    [ -f "$source/$file" ] && [ ! -L "$source/$file" ] || exit 1
    [ "$(stat -f %z "$source/$file")" -le 4096 ] || exit 1
    cp "$source/$file" "$cache/$file"
done
[ "$(cat "$cache/url")" = "$url" ]
[ "$(cat "$cache/sha256.digest")" = "sha256:$digest" ]
[ "$(shasum -a 256 "$cache/data" | cut -d ' ' -f 1)" = "$digest" ]
[ "sha256:$(shasum -a 256 "$cache/imgconv/raw" | cut -d ' ' -f 1)" = "$(cat "$cache/imgconv/raw.digest")" ]
[ "$(stat -f %m "$cache/data")" -le "$(stat -f %m "$cache/imgconv/raw")" ]
# limactl create would prepare its own disk. Mirror the saved-image staging
# path in the pilot binary only, keeping the normal Ubuntu config and boot.
"$node" - "$repo" "$private" "$shared" <<'OVERLAY'
const fs = require("node:fs");
const path = require("node:path");
const [repo, privateDir, shared] = process.argv.slice(2);
const driver = path.join(repo, "internal/vm/lima/driver.go");
const modified = path.join(privateDir, "driver.go");
const source = fs.readFileSync(driver, "utf8");
const start = '\n\tdir, err := os.MkdirTemp("", "homebox-lima-")';
const end = "\n\tif err := stageReadOnlyMedia(ctx, spec.ReadOnlyMedia, filepath.Join(d.options.Home, spec.Name));";
if (source.split(start).length !== 2 || source.split(end).length !== 2 ||
    source.indexOf(end) <= source.indexOf(start)) throw Error("reviewed create hook changed");
const clone = JSON.stringify(path.join(shared, "bin/clone"));
const raw = JSON.stringify(path.join(shared, "cache/imgconv/raw"));
const hook = `
    if runtime.GOOS != "darwin" || spec.Name != "user-vz" || spec.GuestOS != "" || spec.DiskGiB != 20 {
        return errors.New("unexpected pilot instance specification")
    }
    if err := d.prepareImageSSHKey(ctx); err != nil {
        return err
    }
    dir := filepath.Join(d.options.Home, spec.Name)
    if err := os.Mkdir(dir, 0700); err != nil {
        return err
    }
    if err := os.WriteFile(filepath.Join(dir, "lima.yaml"), data, 0600); err != nil {
        return err
    }
    if err := os.WriteFile(filepath.Join(dir, "lima-version"), []byte("2.3.0"), 0444); err != nil {
        return err
    }
    disk := filepath.Join(dir, "disk")
    if err := exec.CommandContext(ctx, ${clone}, ${raw}, disk).Run(); err != nil {
        return fmt.Errorf("strict APFS disk clone: %w", err)
    }
    if err := os.Chmod(disk, 0600); err != nil {
        return err
    }
    if err := os.Truncate(disk, 20 << 30); err != nil {
        return err
    }
`;
const staged = source.slice(0, source.indexOf(start)) + hook + source.slice(source.indexOf(end));
fs.writeFileSync(modified, staged.replace('import (', 'import (\n\t"os/exec"'));
fs.writeFileSync(path.join(privateDir, "overlay.json"), JSON.stringify({Replace: {[driver]: modified}}));
OVERLAY
GOTOOLCHAIN=local "$go" build -overlay "$private/overlay.json" -o "$shared/bin/box" ./cmd/box >"$private/build.log" 2>&1
printf 'private\n' >"$private/canary"
ssh-keygen -q -t ed25519 -N '' -C homebox-pilot -f "$private/client"
cp "$private/client.pub" "$shared/client.pub"
chmod -RN "$shared"
chmod -R a+rX,go-w "$shared"
chmod 0755 "$shared"
OWNER

stage=account-creation
user_uuid=$(uuidgen)
group_uuid=$(uuidgen)
for candidate in $(jot 50 499 450); do
    users=$(dscacheutil -q user -a uid "$candidate")
    groups=$(dscacheutil -q group -a gid "$candidate")
    if [ -z "$users$groups" ]; then worker_id=$candidate; break; fi
done
[ -n "$worker_id" ] || fail
[ -z "$(dscacheutil -q user -a name "$worker")" ] || fail
[ -z "$(dscacheutil -q group -a name "$worker")" ] || fail
record_absent /Users || fail
record_absent /Groups || fail
if launchctl print "system/$label" >/dev/null 2>&1 ||
    [ -e "/Library/LaunchDaemons/$label.plist" ] || [ -L "/Library/LaunchDaemons/$label.plist" ]; then fail; fi

group_attempted=yes
dscl . -create "$group_record" GeneratedUID "$group_uuid"
dscl . -create "$group_record" PrimaryGroupID "$worker_id"
user_attempted=yes
dscl . -create "$user_record" GeneratedUID "$user_uuid"
dscl . -create "$user_record" Password '*'
dscl . -create "$user_record" UserShell /usr/bin/false
dscl . -create "$user_record" IsHidden 1
dscl . -create "$user_record" NFSHomeDirectory "$worker_home"
dscl . -create "$user_record" PrimaryGroupID "$worker_id"
dscl . -create "$user_record" UniqueID "$worker_id"
[ "$(record_id "$user_record")" = "$user_uuid" ] && [ "$(record_id "$group_record")" = "$group_uuid" ] || fail
chown "$worker_id:$worker_id" "$worker_home"
[ "$(as_worker id -u)" = "$worker_id" ] && [ "$(as_worker id -g)" = "$worker_id" ] || fail
case " $(as_worker id -Gn) " in *" admin "*|*" wheel "*) fail ;; esac
[ -z "$(dscl . -read "$user_record" AuthenticationAuthority 2>/dev/null || :)" ] || fail
[ "$(dscl . -read "$user_record" Password)" = 'Password: *' ] || fail
if as_worker test -r "$owner_private/canary"; then fail; fi

stage="worker-setup"
as_worker mkdir -m 0700 "$worker_home/tmp" "$state"

stage=uid-launch-admission
as_worker "$box" host init --no-lan --authorized-key "$stage_dir/client.pub" >/dev/null 2>&1
admit "$@"
stage=uid-launch
guest_attempted=yes
as_worker /usr/bin/timeout -k 10 1800 "$box" new "$guest" --profile ubuntu --force-provision \
    --cpus 2 --memory 4 --disk 20 >/dev/null 2>&1
space 10 || fail

stage=ssh-pins
[ "$(as_worker "$box" ssh "$guest" -- /usr/bin/id -un 2>/dev/null)" = "$worker" ] || fail
as_worker "$box" ssh-config --known-hosts |
    as_owner /bin/sh -c 'cat >"$1/known_hosts"' pins "$owner_private"
exported=$(as_owner awk -v key="homebox-$guest" '$1==key {print $2, $3}' "$owner_private/known_hosts" | sort -u)
guest_keys=$(as_worker "$box" ssh "$guest" -- 'cat /etc/ssh/ssh_host_*_key.pub' 2>/dev/null)
guest_keys=$(printf '%s\n' "$guest_keys" | awk '{print $1, $2}' | sort -u)
[ -n "$exported" ] && [ "$exported" = "$guest_keys" ] || fail
if missing_pin=$(connect_guest /dev/null 2>&1); then fail; fi
case "$missing_pin" in *"Host key verification failed"*) ;; *) fail ;; esac

verify_guest uid
note 'sudo UID run passed doctor, pinned SSH, process/file ownership and loopback listener checks'

stage=system-launch-admission
as_worker /usr/bin/timeout -k 10 120 "$box" stop "$guest" >/dev/null 2>&1
admit "$@"
stage=system-launch
cat >"$pilot/job.plist" <<PLIST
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
    <string>HOMEBOX_HOME=$state</string>
    <string>PATH=$stage_dir/bin:$PATH</string>
    <string>/usr/bin/timeout</string><string>-k</string><string>10</string><string>600</string>
    <string>$box</string><string>start</string><string>$guest</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>AbandonProcessGroup</key><true/>
</dict></plist>
PLIST
plutil -lint "$pilot/job.plist" >/dev/null
job_attempted=yes
launchctl bootstrap system "$pilot/job.plist"
for attempt in $(jot 125); do
    job=$(launchctl print "system/$label")
    job_result=$(printf '%s\n' "$job" | awk '
        /runs = / {runs=$NF}
        /last exit code = / {exitcode=$NF}
        /last terminating signal = / {signaled=1}
        $1=="state" && $2=="=" && !state {state=$3}
        END {
            if (runs<1 || (state!="not" && state!="exited")) print "pending"
            else if (signaled || exitcode!="0") print "failed"
            else print "passed"
        }')
    case "$job_result" in passed) break ;; failed) fail ;; esac
    [ "$attempt" -lt 125 ] || fail
    sleep 5
done
verify_guest system
space 10 || fail
note 'System-domain restart passed the same checks with the original SSH pins'
stage=complete
