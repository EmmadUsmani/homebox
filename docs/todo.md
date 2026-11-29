# To do

Changes to the [approved design](plan.md) require the owner's approval.

## Host and guest follow-ups

- **Autostart reboot tests.** The owner deferred the manual, before-login checks on [Ubuntu](host-setup-linux.md#start-vms-at-host-boot) and [Mac](host-setup-macos.md#start-vms-at-host-boot).
- **Ubuntu GPU passthrough.** Try the iGPU display route or single-GPU passthrough, where the host stops its display and unbinds the GPU while the VM runs.
  [Inject `-device vfio-pci` through `homebox-qemu`](spikes/gpu-passthrough.md#lima-launch-path) since Lima has no VFIO setting. Try virtio-gpu Venus/virgl for graphics only (no CUDA). Incus is the fallback.
- **Windows guests on Ubuntu.** Authorized by the owner on 2026-11-28. Review the [spike's confinement findings](spikes/windows-guests.md) and design a scoped OVMF variable-store and TPM transport before trying Windows Setup, gateway canaries, and pinned SSH. Then add the [remote desktop](decisions.md#macos-base-images-and-windows-guests) as part of the same work.
- **macOS base images.** The owner approved a pre-first-boot checkpoint and held implementation for the Xcode spike ([decision](decisions.md#macos-base-images-and-windows-guests)). Review the [proposed Xcode layer and plan wording](spikes/macos-guests.md#xcode-and-ios-simulator-in-a-base) before building the image-store path.
- **Newer macOS guest.** Verify macOS 26 or 27 with a matching Xcode. The [current profile](spikes/macos-guests.md#from-the-spike-to-the-confined-profile) pins 15.6.1 because the host's Xcode 16.2 supported macOS 15.x.
- **Xcode sources.** Add a locally cached, Apple-signed `.xip` input and a matching Simulator runtime to the image recipe so builds can run without the [host's installed Xcode](spikes/macos-guests.md#ios-simulator).
- **macOS Screen Sharing.** The owner grants [screen capture and input permissions](spikes/macos-guests.md#screen-sharing-over-pinned-ssh) by hand: log in through the VM's window, turn on System Settings → General → Sharing → Screen Sharing, and allow it under Privacy & Security if asked. A worker then restores homebox's loopback-only Screen Sharing job and repeats the pixel, input and reconnect checks.
  Screen Sharing.app is a VNC client. A Linux guest would need a standard VNC server over pinned SSH (KasmVNC isn't one). Windows guests will use a VNC server in the guest over the same pinned SSH path.
- **Android on a Mac host.** A macOS guest can't run the emulator, even on M3 or later, because Apple's nested virtualization covers only generic (Linux) guests. On an M3+ Mac an arm64 Linux guest with nested virtualization could. Revisit when the owner has an M3+ Mac or Apple adds macOS-guest support.
- **Box-in-box.** [Nested KVM and Homebox development worked inside an Ubuntu guest](spikes/box-in-box.md). Make doctor validate the outer endpoints when the inner guest has the same uplink IPv4 addresses, so default base-image provisioning can pass.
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

- **GitHub proxy follow-ups.** Resolve GitHub's upstream addresses through more than one DNS provider; the proxy uses only Quad9 today. Decide whether to proxy `objects.githubusercontent.com` and `codeload.github.com`, so private release assets and archive downloads authenticate.
- **Claude Code proxy.** Verify that a proxied subscription login continues to
  bill the Claude subscription before routing requests. See
  [Agent billing](decisions.md#agent-billing).
- **Codex proxy.** Verify that a proxied ChatGPT sign-in continues to bill the
  ChatGPT subscription before routing requests. See
  [Agent billing](decisions.md#agent-billing).
- **Lima CLOSE_WAIT.** The [unposted draft report](upstream/lima-ssh-forwarder-close-wait.md) waits for the owner. [Guest sshd keepalives](../guest/ubuntu/base.sh) clean up stalled connections.

## Other open work

- Measure [remote desktop](spikes/remote-desktop.md) latency, bandwidth and reconnect behavior over LAN and Tailscale. Test SSH from outside the LAN.
- Verify pinned SSH into the [macOS guest](spikes/macos-guests.md#networking-and-ssh) from a separate laptop over the LAN.
- Review [local lifecycle controls](design/desktop-app.md#local-lifecycle-controls-pending-owner-sign-off) and track remaining [desktop parity](desktop-parity.md).
- Track aggregate allocation enforcement beyond the [host admission floor](architecture.md#host-state-volume-headroom).
- Spike [sleep and resume](images-and-sleep.md) with live process state.
- Verify the factory's optional [systemd user unit](../factory/README.md) on an Ubuntu guest.
- Apply the [browser sandbox setting](../SECURITY.md#browser-processes-inside-the-ubuntu-guest) to existing Ubuntu VMs with `box provision NAME` or **Re-run provisioning**.
- Run macOS VMs as a separate user. Extend [Linux confinement](security-review-2026-11-28-linux.md) when Landlock adds pathname Unix-socket controls and recheck the QEMU launch contract on Lima upgrades.
- Investigate [live gateway socket recovery](decisions.md#gateway-socket-recovery). A stop/start restores egress today.
- **Accepted risk.** With NAT reflection enabled, guests can reach a LAN port forward through the router's public address. See the [gateway limitations](architecture.md#networking-and-isolation-macos).
- **Deferred sign-in.** The [host-assisted sign-in proposal](agent-logins.md) awaits the owner. The longer-term credential proxy is on the [design roadmap](plan.md#phases).

## Dropped

- **Android emulator in a macOS guest.** Apple silicon macOS guests lack Hypervisor.framework. Run the [Android emulator with nested KVM](../smoke/android/README.md) in Ubuntu on a Linux host.

## Verified milestones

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
- **macOS guest and iOS Simulator.** The Sequoia profile boots with pinned SSH
  and the homebox gateway. The [iOS smoke area](../smoke/ios/README.md)
  automates the Simulator boot and sample app.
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
