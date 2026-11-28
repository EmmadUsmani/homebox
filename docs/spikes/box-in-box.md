# Homebox inside a Homebox VM

On 2026-11-28, we ran Homebox at `a431b53` on an Intel x86-64 Ubuntu
26.04 host with 14 GiB RAM and nested KVM enabled. The outer Ubuntu guest
had 4 vCPUs, 6 GiB RAM and a 40 GiB disk. The inner guest had 2 vCPUs,
2 GiB RAM and a 20 GiB disk. Both used loopback-only publishing.

## Reproduce

Build `box` on the Linux host and follow the
[nested KVM prerequisites](../host-setup-linux.md#enable-nested-kvm-for-android).
This run reused an existing Ubuntu profile base image for the outer guest.

```sh
box new nest --nested-virt --cpus 4 --memory 6 --disk 40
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
"$HOME/box" new inner --cpus 2 --memory 2 --disk 20 --force-provision
"$HOME/box" doctor inner  # See the expected diagnostic failure below.
"$HOME/box" ssh inner -- uname -a
go test ./...
```

## Results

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
Its doctor step failed after 206.43 s, and Homebox removed the disposable
VM before creating the named inner guest. The documented
`--force-provision` path created the named guest from scratch with its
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
checks passed. A clean nested doctor result still needs a way to probe the
outer endpoints when their IPv4 addresses overlap with the inner guest's.
