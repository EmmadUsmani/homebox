# To do

Changes to the [approved design](plan.md) require the owner's approval.

## Host and guest follow-ups

The Windows host (phase 6) is also deferred by the owner (2026-12-19): not needed yet.


- **Autostart reboot tests.** On hold again (owner, 2026-12-19). The owner deferred the manual, before-login checks on [Ubuntu](host-setup-linux.md#start-vms-at-host-boot) and [Mac](host-setup-macos.md#start-vms-at-host-boot).
- **Ubuntu GPU passthrough.** Deferred by the owner on 2026-12-19 (not needed yet). Tabled with the path agreed: [single-GPU passthrough](gpu-passthrough.md), with the host display dark while the GPU VM runs. After host SSH: a read-only host check (does T3 Code's server stop with the desktop, what holds the card), a reviewed root helper, `homebox-qemu` VFIO wiring, then an owner-attended test including card reset across stop/start. Incus is the fallback.
- **Windows guests on Ubuntu.** [Windows 11 installed and passed the isolation and desktop checks](spikes/windows-guests.md#windows-11-26h2), including Other hosts over the LAN from an isolated Ubuntu client. Repeat the Ubuntu change tier after the Playwright download failures. Run the Mac change tier and verify the macOS client's Windows Desktop tab, including login, input and reconnect.
- **macOS Screen Sharing.** On hold (owner, 2026-12-19). The owner grants [screen capture and input permissions](spikes/macos-guests.md#screen-sharing-over-pinned-ssh) by hand: log in through the VM's window, turn on System Settings → General → Sharing → Screen Sharing, and allow it under Privacy & Security if asked. A worker then restores homebox's loopback-only Screen Sharing job and repeats the pixel, input and reconnect checks.
  Screen Sharing.app is a VNC client. A Linux guest would need a standard VNC server over pinned SSH (KasmVNC isn't one). Windows guests will use a VNC server in the guest over the same pinned SSH path.
- **Android on a Mac host.** A macOS guest can't run the emulator, even on M3 or later, because Apple's nested virtualization covers only generic (Linux) guests. On an M3+ Mac an arm64 Linux guest with nested virtualization could. Revisit when the owner has an M3+ Mac or Apple adds macOS-guest support.
- **GPU in Linux VMs on a Mac (krunkit spike).** VZ gives Linux guests no GPU acceleration. Lima 2.x lists a `krunkit` driver, which uses libkrun on Hypervisor.framework and passes Vulkan from the guest to Metal through virtio-gpu. Spike whether box's Seatbelt profile, gateway NIC and pinned SSH work with it, and what GPU workloads run. Not yet verified with Lima 2.3.0. See [the VM layer](architecture.md#the-vm-layer).
- **USB passthrough on Ubuntu hosts.** Back in the backlog (owner, 2026-12-19). The draft [spike PR #77](https://github.com/EmmadUsmani/homebox/pull/77) attached a Samsung phone by port to a confined Ubuntu guest: only the selected device node opened, sibling nodes were refused, and `adb` in the guest saw the phone as `unauthorized`. The phone never showed its "Allow USB debugging?" prompt, so install, reboot and reattach checks didn't run. Learned: every replug or USB mode change gives the phone a new node, which the prototype only picks up on a VM restart, and GNOME auto-mounts the phone over MTP and holds an interface. Then build it per the [plan](usb-passthrough.md); the owner approved its `plan.md` wording on 2026-12-19.
- **Drop "experimental" from the Claude and Codex proxies.** Agreed by the owner on 2026-12-23, low priority: they're first-class features. Change the `--claude` and `--codex` help text, the headings in [architecture](architecture.md#experimental-agent-credential-proxies) and the [credential proxy design](credential-proxy.md#experimental-agent-proxies) with the links to them, and the wording in [SECURITY.md](../SECURITY.md#secrets-in-the-vm) and [desktop parity](desktop-parity.md).
- **Codex proxy: refused side requests.** Seen on 2026-12-21 in the Tabletop Arcade build VM. About 70% of `box-codex` requests get a local 403 (`upstream_status` 0), in a steady two-refused, one-allowed pattern during each turn, and every `box-codex exec` reports `MCP server unavailable server_name="codex_apps"`. Turns still succeed. The proxy allows only the [model routes](credential-proxy.md#experimental-agent-proxies), so these are Codex calls outside them, probably apps/MCP and similar (inference: the log line has no path). Next: log the refused method and path (no query string) at the existing audit rate. Then decide per route whether it stays denied and documented, or the `box-codex` wrapper turns the feature off so it stops calling.
- **Ubuntu NVMe migration.** The owner deferred moving homebox data to the [NVMe drive](host-setup-linux.md#diagnose-slow-vm-storage).

## Cross-machine checks

- **Other hosts verified on 2026-11-28.** The Mac app listed an Ubuntu-hosted
  VM, showed live status, opened Terminal and a file, and showed Unreachable
  for a separate test alias. See the [cross-machine run](test-runs.md#mac-to-ubuntu-over-the-lan).
- **Mac app KasmVNC verified on 2026-11-28.** Xfce rendered over pinned SSH
  across the LAN, accepted input, and rendered again after reconnecting.
  Browser reload remains open. The [CLI desktop command](observability.md#remote-desktop-phase-2)
  runs on the VM host.

## Agent factory and upstream follow-ups

- **Lima CLOSE_WAIT.** The [unposted draft report](upstream/lima-ssh-forwarder-close-wait.md) is on hold (owner, 2026-12-19). [Guest sshd keepalives](../guest/ubuntu/base.sh) clean up stalled connections.

## Other open work

- **Tailscale in guests (phase 2).** Deferred by the owner on 2026-12-19 (not urgent). A VM joins the tailnet with a tagged auth key and its own restricted access rules, never the owner's login. See [Tailscale inside the VM](../SECURITY.md#tailscale-inside-the-vm).
- Measure [remote desktop](spikes/remote-desktop.md) latency, bandwidth and reconnect behavior over LAN and Tailscale. Test SSH from outside the LAN.
- Verify pinned SSH into the [macOS guest](spikes/macos-guests.md#networking-and-ssh) from a separate laptop over the LAN.
- Design desktop image management and a combined live resource view. The
  [parity audit](desktop-parity.md) tracks the remaining CLI coverage. The
  [local lifecycle controls](design/desktop-app.md#local-lifecycle-controls)
  were approved on 2026-12-19.
- Track aggregate allocation enforcement beyond the [host admission floor](architecture.md#host-state-volume-headroom).
- Follow the [sleep and resume spike](spikes/sleep-resume.md) with a supported
  Linux lifecycle, and verify the complete Homebox VZ configuration on a Mac.
- Verify the factory's optional [systemd user unit](../factory/README.md) on an Ubuntu guest.
- Apply the [browser sandbox setting](../SECURITY.md#browser-processes-inside-the-ubuntu-guest) to existing Ubuntu VMs with `box provision NAME` or **Re-run provisioning**.
- Run macOS VMs as a separate user. The [Ubuntu-first pilot script](spikes/macos-vm-user.md#pilot-for-owner-review) is reviewed and the owner said the plan looks good (2026-12-19). It waits for a window with at most one other VM running; run it only on the owner's word, with the password entered through a private prompt. The [account spike](spikes/macos-vm-user.md) traces the current launch and records the approval commands for a headless pilot.
- Extend [Linux confinement](security-review-2026-11-28-linux.md) when Landlock adds pathname Unix-socket controls and recheck the QEMU launch contract on Lima upgrades.
- **Accepted risk.** With NAT reflection enabled, guests can reach a LAN port forward through the router's public address. See the [gateway limitations](architecture.md#networking-and-isolation-macos).
- **Deferred sign-in.** The [host-assisted sign-in proposal](agent-logins.md) awaits the owner. The longer-term credential proxy is on the [design roadmap](plan.md#phases).

## Dropped

- **Android emulator in a macOS guest.** Apple silicon macOS guests lack Hypervisor.framework. Run the [Android emulator with nested KVM](../smoke/android/README.md) in Ubuntu on a Linux host.

## Verified milestones

- **Box-in-box.** [Default base-image provisioning and doctor passed](spikes/box-in-box.md#default-base-image-verification)
  inside a nested Ubuntu guest. A packet capture confirmed that both
  overlapping IPv4 destinations were probed through both virtual routers.
- **Host and desktop support.** The CLI and Wails desktop app run on macOS and
  supported x86-64 Ubuntu. The Ubuntu remote desktop runs over pinned SSH
  and supports one-shot plain-text clipboard transfers. See
  [desktop observability](observability.md) and the
  [native verifier results](test-runs.md).
- **Ubuntu images and LAN access.** Both hosts support saved disks and
  automatic base images with `box image rebuild`. See
  [the Ubuntu base recipe](../images/base-ubuntu/README.md), the
  [smoke image recipe](../images/homebox-smoke/README.md),
  [Linux image verification](images-and-sleep.md#linux-verification) and
  [Linux LAN publishing measurements](host-setup-linux.md#lan-publishing-verification).
- **Newer macOS guest.** The macOS 27.2 checkpoint boots with normal
  confinement and pinned SSH. See the [verification](spikes/macos-guests.md#macos-272-verification).
- **Xcode sources.** The [iOS smoke area](../smoke/ios/README.md) passed using
  the signed Xcode 27.2 archive and cached iOS 27.2 runtime bundle. The
  empty-cache download also worked while signed out.
- **Host confinement.** The isolation reviews above record the Mac and Linux
  hardening and coverage, including SSH relay ownership and gateway fixtures.
- **Guest factory.** The [verified factory runs](../factory/README.md#verified-guest-runs)
  completed one turn on a Mac-hosted guest and ten turns on a Linux-hosted guest.
- **Repeatable smoke tests.** The [smoke runner](../smoke/README.md#container-image-cache)
  caches container images on the host. Cold cache fills still depend on Docker
  Hub availability and anonymous pull quotas. The [change tier](../README.md#testing)
  uses the normal homebox image store by default and also supports an alternate
  store or archive. Its history records the source and disk digest. The VM
  lifecycle test verifies Docker UDP DNS via multiple public resolvers.
- **Guest tooling.** Ubuntu installs [uv through mise](../guest/common/mise.sh).
