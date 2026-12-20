# GPU passthrough on the Ubuntu host (plan)

Status: planned, not built. The owner tabled it on 2026-12-19 after agreeing
the path below (see the [decision](decisions.md#gpu-passthrough-host-display)).
It is [phase 5 of the design](plan.md): `nvidia-smi` and a CUDA job in an
isolated VM, through Lima first. The [spike](spikes/gpu-passthrough.md) holds
the host observations, the QEMU arguments and the confinement analysis.

## Goal

Give one homebox VM the whole RTX 3080 Ti (GPU and its HDMI audio) for CUDA
work. Give the card back to the host desktop when that VM stops, with no
reboot, cable move or firmware change. The host screen is dark while the GPU
VM runs, and the owner accepts that.

## What a switch does to the host

Handing the card over means stopping the display manager, because the login
screen and desktop hold the card. Logging out isn't enough.

| On the host | When the GPU VM starts |
|---|---|
| App windows (T3 Code, the homebox desktop app, browsers, terminals) | Close. Unsaved work is lost |
| Commands started from those terminals | Usually stop, unless detached |
| System services (SSH server, Tailscale, Docker) | Keep running |
| homebox VMs already running | Expected to keep running: Lima detaches them and Ubuntu doesn't kill user processes at logout by default. VMs started by [`box autostart`](host-setup-linux.md#start-vms-at-host-boot) run under the lingering user manager. Unverified for VMs started from a desktop terminal |

When the GPU VM stops, the login screen returns and the owner logs in again.
Ubuntu doesn't restore the previous windows.

## Steps

1. **SSH into the host (prerequisite, outside homebox).** With the screen dark,
   the owner uses and recovers the host over SSH from the laptop. This is the
   owner's own developer convenience, not part of homebox: box only sets up SSH
   into guests and never relies on host SSH. The owner uses
   [Tailscale SSH](host-setup-linux.md#reach-the-host-without-a-monitor),
   which also keeps a headless host usable without a monitor. Done on
   2026-12-19.
2. **Read-only host check.** Before building anything, record:
   - whether T3 Code's server on the host stops with the desktop session (if it
     does, agents lose the host until the owner logs back in, apart from
     host SSH, which agents may use);
   - which processes hold the RTX (`nvidia-smi`, the compositor, Xwayland,
     `nvidia-persistenced`, Steam);
   - whether a VM started from a desktop terminal survives stopping the
     display manager.
3. **Root helper.** Box stays unprivileged. One fixed, reviewed script,
   allowed by a single sudoers rule, does the switch and accepts only the RTX
   group's two functions (`0000:01:00.0` GPU and `0000:01:00.1` audio).
   - **To the VM:** require confirmation that the host is reachable without its display
     (box doesn't check how), stop the display manager,
     stop `nvidia-persistenced`, report and refuse if anything still holds the
     card, unload the NVIDIA modules, bind both functions to `vfio-pci`.
   - **Back to the host:** unbind from `vfio-pci`, reload the NVIDIA modules,
     start the display manager.
   - On any failure it puts the card back on the NVIDIA driver and restarts
     the display manager, so a failed switch leaves a working desktop.
4. **Box wiring.** An opt-in per VM flag. `homebox-qemu` adds the
   [`-device vfio-pci` arguments](spikes/gpu-passthrough.md#lima-launch-path),
   since Lima has no VFIO setting. QEMU's confinement gains only
   `/dev/vfio/vfio` and the RTX group node, the VFIO ioctls, and a finite
   memlock limit sized to the VM's memory, as listed in
   [what box would need](spikes/gpu-passthrough.md#what-box-would-need).
   Starting the VM calls the helper first; stopping it calls the helper after
   QEMU exits. Only one GPU VM runs at a time. Status and doctor show who holds
   the card.
5. **Owner-attended hardware session.** Run step 4 of the spike's
   [owner steps](spikes/gpu-passthrough.md#owner-steps-for-a-hardware-session)
   from the laptop over host SSH: guest NVIDIA driver and CUDA, `nvidia-smi`,
   `deviceQuery` and `vectorAdd`, then a guest reboot and two full stop/start
   cycles without a host reboot. Check that the host desktop comes back after
   each cycle. The spike's steps 1–3 (cable, UEFI and early binding) are for
   the Intel-display route and aren't needed here.
6. **Fallback.** If the card doesn't reset between runs, single-GPU
   passthrough fails. Then the options are the
   [other display routes](spikes/gpu-passthrough.md#host-display-options) or
   Incus, both owner decisions.

## Security

Passthrough is an opt-in exception, like USB passthrough. The IOMMU confines
the card's DMA to the guest's memory, and the guest gets the whole card but no
other host device. The root helper is the new privileged surface: it takes no
arguments beyond on or off, touches only the two fixed functions, and is
reviewed like confinement code. Changes go into [SECURITY.md](../SECURITY.md)
when the code lands.

## Open

- Whether the card resets cleanly (untested).
- Mac hosts are outside this plan. Lima's `krunkit` driver is a possible route
  to GPU work in Linux VMs there; see the [to-do list](todo.md).
- The flag and command names, decided when step 4 is built.
