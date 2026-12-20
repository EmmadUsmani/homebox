# Sleep and resume spike

## Ubuntu experiment

The experiment used an x86-64 Ubuntu 26.04.1 LTS host with KVM, Lima 2.3.0
and QEMU 10.2.1. The Ubuntu guest had 2 vCPUs, 2 GiB RAM and a 20 GiB
qcow2 disk. A disposable store gave it its own SSH keys, gateway, and
loopback publications. The standard `box new --force-provision` boot
used the normal `homebox-qemu` launcher, Landlock and seccomp.
QMP ran over the existing Lima instance socket. See the
[QMP reference](https://www.qemu.org/docs/master/interop/qemu-qmp-ref.html)
and [Linux isolation architecture](../architecture.md#networking-and-isolation-linux).

The guest HTTP server exposed its PID, boot ID, a random value held only
in memory, and an in-memory request counter. A persistent pinned SSH
command printed its shell PID and a numbered heartbeat every second.
A second pinned SSH session used a five-second server-alive interval and
three missed replies as its timeout. Fresh pinned SSH probes measured guest
wall time against the host midpoint of each round trip and read the guest's
NTP synchronization flag. `box doctor` checked the gateway, public egress,
private-destination denial and process confinement.

### Pause in RAM

| Planned pause | QMP `stop` | QMP `cont` | Wake request to first successful HTTP reply | Guest clock immediately after wake |
|---|---:|---:|---:|---:|
| 8 s | 23 ms | 214 ms | 342 ms | 8.8 s behind host |
| 45 s | 21 ms | 83 ms | 294 ms | 54.0 s behind host |

The HTTP measurements include launching the local QMP and HTTP clients.
QMP reported `paused` throughout each hold. The same pinned SSH connection
with server-alive probes disabled continued the same shell and heartbeat
sequence after both holds. It emitted no heartbeats while paused. The client
with the shorter keepalive deadline survived the 8-second hold and timed out
during the 45-second hold. The HTTP port timed out during each hold. After
wake it returned the same boot ID, PID and in-memory token, with a continuing
counter. The test used loopback publications.

The same QEMU, Lima hostagent and gateway process identities remained in
place. QEMU was still resident, at roughly 1.3–2.0 GiB RSS over the samples
while the host was under memory pressure. The qcow2 stayed at about 5.18 GiB
allocated and the pause added no state file. Doctor recorded 93 passes and one
expected skip before the pause and after each wake, including public TCP,
UDP DNS, NTP and IPv4 echo, the confinement and gateway checks, and
private-destination denials. Lima answers built-in gateway ICMP locally,
which accounts for the skip.

The clock errors were cumulative across the two holds. The NTP synchronized
flag stayed set and the guest was still 54.6 seconds behind after the
post-wake doctor run. Check actual time error before TLS or other
time-sensitive work when implementing wake.

### Disk-backed state

With the guest paused, QMP `migrate` to a new file inside the Lima instance
directory returned `Permission denied`. QEMU's Landlock profile allows
writes to the existing disk and selected outputs, and denies regular file
creation there. The original VM stayed paused and `cont` resumed it.

The HMP `savevm` command through QMP worked on the allowed qcow2 disk.
It took 15.4 seconds and reported 1.93 GiB of VM state. Allocated qcow2
space grew by 1.93 GiB, from 5.18 to 7.11 GiB. After flushing the disk,
QMP `quit` ended the original QEMU process and Box released its gateway.
The HTTP listener was unavailable with QEMU down.

A temporary build appended `-loadvm` with the fixed snapshot tag for this
disposable VM. It used the standard launcher and established a new gateway
attachment under the same confinement rules. The first HTTP reply arrived
9.4 seconds after issuing the prototype `box start`. It had the same guest
boot ID, server PID and memory token, and the counter went from 6 to 7.
Lima's start readiness check kept waiting because it generated a new
cloud-init instance ID for the boot check. The resumed guest still held
its original boot-completion ID. A supported restore path needs separate
readiness semantics even though the guest and HTTP publication resumed.

New pinned SSH connections worked, and doctor again passed 93 checks with
the same expected ICMP skip. The QEMU, hostagent and gateway all had new
process identities and retained their seccomp filters and no-new-privileges
flags. The disk experiment checked new connections. The established SSH
session checks above covered the in-memory pauses.

After disk restore the guest was about 80 seconds behind the host, with
NTP still reporting synchronization. Chrony was active. Requesting a
step on the next qualifying update and a burst of samples did not correct
the offset during the 14-second observation. Automatic resynchronization
time remains unmeasured.

The internal snapshot couples disk rollback to RAM restore. It proved
that a confined fresh QEMU can recover the guest's process state. A
production sleep needs single-use state tied to the disk and safeguards
against replay or rollback. Lima's running QEMU snapshot commands already
use the HMP monitor. Its stopped-instance snapshot commands use
`qemu-img` disk operations. [Lima QEMU snapshot code](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/qemu/qemu.go)
and [QEMU monitor commands](https://www.qemu.org/docs/master/system/monitor.html).

## Recommended design

- Keep idle detection separate from the driver operation. Start with explicit
  lifecycle transitions and expose whether the VM is paused in RAM or has a
  disk-backed state. Serialize lifecycle, disk and configuration operations
  with the existing store lock. Track backend state directly, since a live
  host PID alone cannot distinguish a paused VM from a running VM.
- Keep the gateway and listeners attached during in-memory pause. Define
  wake and probe readiness before returning success. SSH clients and
  application peers enforce their own timeouts. A RAM pause still occupies
  host memory and ends if the VM process or host exits.
- Prototype a single-use, disk-backed state paired with the original disk.
  Resume through a dedicated driver path that rebuilds the same device and
  CPU configuration, starts confinement and the gateway first, then restores
  before the guest boots. Explicitly verify the guest's time and networking
  after wake. Expect to reconnect sessions when host-side network processes
  are rebuilt.
- Treat saved memory as sensitive host-local state that can hold credentials.
  Reserve storage before saving, use private files in the instance directory,
  and publish a complete state marker only after the state and disk are
  durable. Prevent a cold boot, resize or configuration edit from using a disk
  paired with pending state. Consume the marker on successful wake and
  define explicit discard and crash recovery so a stale state can never
  replay against a changed disk. Check compatibility with the recorded
  hypervisor, host, CPU and device configuration on wake.

## macOS research

Apple introduced save and restore in macOS 14. The Virtualization process
validates its actual configuration with `validateSaveRestoreSupport()`,
pauses the VM, and calls `saveMachineStateTo`. A new stopped VM with the
same configuration and external resources calls `restoreMachineStateFrom`,
which leaves it paused, then calls `resume`. Apple says the state file is
encrypted for the originating Mac and user. The save excludes external
resources such as the disk. Apple demonstrates this with a macOS guest.
Homebox's Ubuntu configuration needs its own validation and live test.
[Apple's WWDC walkthrough](https://developer.apple.com/videos/play/wwdc2023/10007/?time=153),
[configuration validation](https://developer.apple.com/documentation/virtualization/vzvirtualmachineconfiguration/validatesaverestoresupport%28%29)
and [restore API](https://developer.apple.com/documentation/virtualization/vzvirtualmachine/restoremachinestatefrom%28url%3Acompletionhandler%3A%29).

Lima 2.3.0 starts the VZ machine inside its hostagent. Its VZ snapshot
methods return an unimplemented error. The hostagent owns the VM object,
so a small Lima change or upstream interface would need to expose pause,
save, restore and resume inside that process. A separate Box process
cannot restore state into the existing VM object. The Lima restore path
needs to reuse the machine identifier, disk, EFI store and effective
device configuration. It also needs to establish drivers and readiness
around a resumed guest without running a cold-boot identity reset.
[Lima VZ machine setup](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vm_darwin.go)
and [Lima VZ driver](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/vz/vz_driver_darwin.go).

The first Mac check should validate the complete Homebox configuration
under normal Seatbelt confinement, including the built-in network plus
Lima's file-handle attachment for the Box gateway. On restore, Lima needs
fresh socket endpoints and Box needs to attach a confined gateway before
the guest runs. Check whether the attachment is supported, whether the
guest keeps or renews its lease, and whether the guest clock, pinned SSH,
HTTP publications and egress recover. Measure state size, pause, save and
wake time on that system. The Mac section is source research. Runtime
support and performance remain unverified.
[Apple's file-handle network attachment](https://developer.apple.com/documentation/virtualization/vzfilehandlenetworkdeviceattachment)
and [Homebox's macOS isolation architecture](../architecture.md#networking-and-isolation-macos).
