# To do

Changes to the [approved design](plan.md) require the owner's approval.

## Host and guest follow-ups

- **Autostart reboot tests.** The owner deferred the manual, before-login checks on [Ubuntu](host-setup-linux.md#start-vms-at-host-boot) and [Mac](host-setup-macos.md#start-vms-at-host-boot).
- **Ubuntu GPU passthrough.** Try the iGPU display route or single-GPU passthrough, where the host stops its display and unbinds the GPU while the VM runs.
  [Inject `-device vfio-pci` through `homebox-qemu`](spikes/gpu-passthrough.md#lima-launch-path) since Lima has no VFIO setting. Try virtio-gpu Venus/virgl for graphics only (no CUDA). Incus is the fallback.
- **Windows guests on Ubuntu.** Review the [spike's confinement findings](spikes/windows-guests.md) and design a scoped OVMF variable-store and TPM transport before trying Windows Setup, gateway canaries, and pinned SSH.
- **macOS base images.** Wait for the owner's exception to the [approved design](plan.md#images), then verify the [clone identity reset](spikes/macos-guests.md#base-images).
- **Newer macOS guest.** Verify macOS 26 or 27 with a matching Xcode. The [current profile](spikes/macos-guests.md#from-the-spike-to-the-confined-profile) pins 15.6.1 because the host's Xcode 16.2 supported macOS 15.x.
- **Xcode from inside the guest.** Install from a cached `.xip` and run `xcodebuild -downloadPlatform iOS` in the guest to replace the [host copy step](spikes/macos-guests.md#ios-simulator).
- **macOS Screen Sharing.** Grant [screen capture and input permissions](spikes/macos-guests.md#screen-sharing-over-pinned-ssh) by hand.
- **Box-in-box.** Try homebox inside an Ubuntu VM on a Linux host with [`--nested-virt`](host-setup-linux.md#enable-nested-kvm-for-android). Apple's nested virtualization needs M3 or later and a Linux guest, which rules out the M2 Macs.
- **Ubuntu NVMe migration.** The owner deferred moving homebox data to the [NVMe drive](host-setup-linux.md#diagnose-slow-vm-storage).

## Cross-machine checks

- Verify the Mac app's [Other hosts view](observability.md#vms-on-other-hosts) against an Ubuntu-hosted VM.
- Verify [KasmVNC over the LAN](observability.md#remote-desktop-phase-2) from the Mac to an Ubuntu-hosted VM.

## Agent factory and upstream follow-ups

- **GitHub credentials.** Scope a [fine-grained PAT](agent-logins.md#proposal-pending-owner-approval) to selected repos with Contents, Pull requests and Issues read/write, plus Workflows when changing CI files. Omit Administration to block repo creation and deletion.
  Create repos in a separate host-side step, use the owner's GitHub noreply address for commits, and block force-pushes and deletion on main with a ruleset.
- **Lima CLOSE_WAIT.** Draft an upstream report on the Lima 2.3.0 SSH forwarder for the owner to review. Leave it unposted. [Guest sshd keepalives](../guest/ubuntu/base.sh) clean up stalled connections.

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
