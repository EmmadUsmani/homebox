# Homebox inside a Homebox VM

On 2026-11-28, we ran Homebox at `a431b53` on an Intel x86-64 Ubuntu
26.04 host with 14 GiB RAM and nested KVM enabled. The outer Ubuntu guest
had 4 vCPUs, 6 GiB RAM and a 40 GiB disk. The inner guest had 2 vCPUs,
2 GiB RAM and a 20 GiB disk. Both used loopback-only publishing.

## Reproduce

Build `box` on the Linux host and follow the
[nested KVM prerequisites](../host-setup-linux.md#enable-nested-kvm-for-android).
Check available memory with `free -g` on the host and again in the outer
guest before creating a VM. Use a fresh state directory and loopback-only
publishing at both levels.

```sh
scratch=$(mktemp -d "$HOME/.hb.XXXXX")
export TMPDIR="$scratch" HOMEBOX_HOME="$scratch/b"
box host init --no-lan
box new nest --nested-virt --cpus 4 --memory 6 --disk 45 --force-provision
box ssh nest
```

Inside the outer guest, check that `/dev/kvm` exists, clone the project, and
run `scripts/setup-ubuntu.sh --host-only` as the guest user. Start a fresh SSH
session so it picks up the new `kvm` group membership. Install the Go version
from `go.mod` and build the CLI. Use short paths on disk for test scratch and
inner VM state so the Lima Unix sockets fit.

```sh
mkdir -p "$HOME/t"
export TMPDIR="$HOME/t" HOMEBOX_HOME="$HOME/b"
go build -o "$HOME/box" ./cmd/box
"$HOME/box" host init --no-lan
"$HOME/box" doctor
"$HOME/box" new inner --cpus 2 --memory 3 --disk 24
"$HOME/box" image ls
"$HOME/box" doctor inner
"$HOME/box" ssh inner -- uname -a
go test ./...
"$HOME/box" rm -f inner
```

Exit the outer guest and run `box rm -f nest` on the host.

## Original spike results

| Check | Result |
| --- | --- |
| Outer create from profile base image | 111.10 s |
| Inner fresh create to the first successful `box ssh inner -- true` | 15.74 s, sampled at roughly one-second intervals |
| Inner fresh create through provisioning | 196.48 s |
| GCC 15.2.0 compile in the outer VM | 2.40 s median (2.40–2.46 s) |
| Same compile in the inner VM | 2.54 s median (2.51–2.55 s) |
| `go test ./...` in the outer VM | Passed in 5.71 s |

The benchmark compiled and linked the same generated C translation unit
with 2,000 functions, using `gcc -O2` for three runs per guest. Each output
binary ran successfully. The inner median was about 6% longer for this
workload.

The outer guest ran Ubuntu kernel `7.0.0-38-generic` with Landlock ABI 8.
`scripts/setup-ubuntu.sh --host-only` installed the prerequisites and
`box host init` passed under the guest user's new login. Before an inner VM
existed, `box doctor` reported the free-space floor and skipped guest checks.
The inner guest reported the same kernel via SSH. Its QEMU process held
`/dev/kvm`, a KVM VM descriptor and two KVM vCPU descriptors.

Before the first inner create, the outer state filesystem had 30.8 GiB
available. With the inner VM running it still had about 25 GiB free and
3,108 MiB of available memory. The 10 GiB free-space floor was met and
neither VM reported an out-of-memory failure.

### Doctor and overlapping IPv4 addresses

The default inner create booted and provisioned a disposable Ubuntu base VM.
Its doctor step failed after 206.43 s. Homebox removed the disposable
VM and the default create stopped. A separate `--force-provision`
run created the named guest from scratch with its
normal confinement. A separate `box doctor inner` reported 90 passes,
two failures, and two skips. The skips were for the outer router HTTP
control and Lima's locally answered built-in gateway ICMP check.

The failing ICMP probes target the outer guest's Homebox uplink through
the normal path and its Lima uplink through the restricted SLIRP path.
Both guests have the same IPv4 address on each of those interfaces.
Inside the inner guest, `ip route get` resolves each target as a local
route through loopback even with the corresponding output interface
specified. Interface-bound pings receive replies from the inner guest
itself. TCP and UDP deny checks, QEMU confinement, and public egress
checks passed.

Doctor now probes an overlapping address directly through the selected
virtual router. It keeps the requested IPv4 destination and looks for a
matching reply on that NIC. See [the diagnostic path](../architecture.md#networking-and-isolation-linux).

#### Default base-image verification

On 2026-12-19, the `c9c2cde` build ran on x86-64 Ubuntu with Lima 2.3.0
and QEMU 10.2.1. The outer guest used `--nested-virt`, 4 vCPUs, 6 GiB
RAM and a 45 GiB disk. The run restricted the outer QEMU process to
the host's performance cores after an earlier attempt hit outer-kernel
stalls during inner package downloads. The inner guest used 2 vCPUs,
3 GiB RAM and a 24 GiB disk. The disposable base VM held a KVM VM
descriptor and two KVM vCPU descriptors.

With an empty image store in the outer guest, the default `box new`
provisioned a disposable base VM. Homebox saved `base-ubuntu`, booted the
named inner VM from that image, applied its image updates, and accepted
pinned SSH. Doctor passed 92 checks with zero failures and two skips on
both VMs. The skips were the unavailable outer router HTTP control and
Lima's locally answered built-in gateway echo.

Both outer uplink addresses resolved to local routes inside the named
inner VM, and each former interface-bound ping got a local reply. During
doctor, a packet capture saw echoes for both original IPv4 destinations
leave on each NIC. All four Ethernet frames targeted the virtual router
MAC learned by ARP on that NIC. The rate-limited Homebox gateway log
lacked corresponding ICMP denial entries for this run.
