# Windows guests on Ubuntu

On the Ubuntu x86-64 host, the Windows profile installed Server 2025
Desktop Experience through confined QEMU/KVM and Lima 2.3.0. Secure Boot,
TPM, pinned OpenSSH, gateway canaries and the native desktop viewer passed.
See [Windows 11 26H2](#windows-11-26h2) for the client profile and media.

The initial paused preflight confirmed that the existing wrapper denied an
unlisted writable UEFI variable store and Lima's path-based TPM connection.

## Lima and installer media

Lima 2.3.0 ships experimental QEMU templates for Windows 11 and Windows
Server 2025. Both passed `limactl validate` on this host. They use plain mode
and generate Joliet unattended setup media. The Windows 11 template enables
TPM by default and expects a local English (United States) ISO. The Server
template links to Microsoft's evaluation ISO and defaults to TPM disabled.
See the [versioned Lima instructions](https://github.com/lima-vm/lima/blob/v2.3.0/website/content/en/docs/usage/guests/windows.md)
and [Windows 11](https://github.com/lima-vm/lima/blob/v2.3.0/templates/windows-11.yaml)
and [Server 2025](https://github.com/lima-vm/lima/blob/v2.3.0/templates/windows-2025.yaml)
templates.

Microsoft's [consumer download page](https://www.microsoft.com/en-us/software-download/windows11)
listed Windows 11 26H2 x64 multi-edition media during the spike. Lima's
template was written for 25H2. The fallback source is the
[Windows Server 2025 Evaluation Center](https://www.microsoft.com/en-us/evalcenter/download-windows-server-2025),
English (United States), 64-bit ISO. The exact Server media and checksum
are recorded in the [evaluation results](#server-evaluation-results).

## Host checks and preflight

The host had Lima 2.3.0, QEMU 10.2.1, readable and writable access to
`/dev/kvm`, Landlock ABI 8, Microsoft-keyed OVMF firmware and 345 GiB free
on the disk at the initial check. `swtpm`, `swtpm-tools` and a Joliet ISO
generator were absent. On an existing host, install those packages with:

```sh
sudo apt-get install swtpm swtpm-tools genisoimage
```

The scratch preflight used 512 MiB and one vCPU. It invoked the current
`homebox-qemu` wrapper with an inherited socket connected to the confined
homebox gateway, an SSH-only SLIRP NIC, and a headless Q35 machine with
KVM required. Each attempt used a fresh gateway process and temporary
runtime directory. No guest instructions ran.

| Check | Result |
|---|---|
| Paused QEMU launch with read-only OVMF code | Stayed up with KVM required and `Seccomp=2` |
| Add a writable copy of the Microsoft-keyed OVMF variable store | QEMU failed to open the file with `Permission denied` |
| Add Lima's path-based TPM character device with a local Unix stream listener as a canary | QEMU failed to connect with `Operation not permitted` |
| Existing confinement, gateway and relay package tests | Passed on the host |

The [QEMU Landlock rules](../../internal/confine/landlock_linux.go) give
write access to the instance disk and selected runtime files. They do
not permit writes to a separate UEFI variable store. The
[QEMU seccomp filter](../../internal/confine/seccomp_linux.go) denies
`connect(2)`, including the pathname socket used by
[Lima's QEMU TPM backend](https://github.com/lima-vm/lima/blob/v2.3.0/pkg/driver/qemu/qemu.go).
The TPM canary only exercised the connection step. Lima 2.3.0 also emits
a single read-only firmware drive, so it needs a Windows firmware path that
provides the writable variable store. The Server template
avoids that step by default, but it still needs the Secure Boot firmware
path and unattended media tooling for this spike.

## Proposed path

Keep the first implementation behind Lima. Review an exact per-instance
Landlock rule for a precreated OVMF variable store and an inherited, already
connected TPM transport that preserves QEMU's `connect(2)` denial. Check
whether QEMU's TPM protocol and Lima's launch path can use that transport
and confine the TPM service to its own state. Review the broad hostagent
permissions that could otherwise be required to run ISO assembly and TPM
helpers. If Lima needs changes, pursue them upstream before proposing
a separate driver. A departure from the plan's Lima requirement needs the
owner's approval.

Repeat the install at up to 6 GiB and four vCPUs with an unattended answer
file and a throwaway local account. Keep unattended media, guest credentials
and the writable VM state disposable. Use the gateway NIC for the default
route and DNS. Keep the SSH NIC limited to ingress through the existing
relay, and check guest routes after each reboot. Set up Windows OpenSSH
Server and enroll its host key from a trusted provisioning channel before
connecting with the pinned client configuration.

Record elapsed time from start to pinned SSH and run `git --version` and
a small PowerShell command over that session. Test successful public DNS
and HTTPS through the gateway, denial against live host and LAN canaries
and private ranges, egress loss when the gateway exits, and SSH refusal
after a host-key mismatch. Retain only the public ISO if it is useful for
retries.

Add the remote desktop in the same work (owner, 2026-11-28). Run a VNC
server inside the guest as a Windows service, such as UltraVNC or
TightVNC, so it shows the login screen and UAC prompts. Bind it to the
guest's loopback only, create its password on the VM's first boot and
keep it out of saved images, and block its port on the guest's NICs with
Windows Firewall as well. Reach it over the VM's pinned SSH and show it in
box's noVNC viewer, the same path as the
[macOS guest's Screen Sharing](macos-guests.md#screen-sharing-over-pinned-ssh).
Nothing new runs on the host. Don't use QEMU's host-side display, which
would need a connection to the host from the laptop. Record latency,
resolution, input, reconnect and whether a display driver is needed to
change the resolution. RDP stays an option if VNC proves too slow.


## Confined launcher follow-up

A paused Q35/KVM preflight ran with the Windows launcher policy under
the hostagent's Landlock and seccomp rules. QEMU opened the writable
Microsoft-keyed OVMF variables and started with the real `swtpm`
backend through an inherited socketpair. The preflight did not execute
guest instructions. Regression tests exercised exact-file write access,
a rejected symlink, the Linux launch policy and the TPM child's state and
socket restrictions.

Microsoft listed Windows 11 26H2 x64, build `26300.9457`, but its download
endpoint rejected the scripted link request. A manual download of the
English (United States), x64 multi-edition ISO from the consumer page can
be staged at `~/.homebox/iso/Win11_26H2_English_x64.iso`. The official
[Server 2025 evaluation link](https://aka.ms/WinServ2025iso-enus) supplied
`26100.32230.260111-0550.lt_release_svc_refresh_SERVER_EVAL_x64FRE_en-us.iso`
(8,152,356,864 bytes,
SHA-256 `7b052573ba7894c9924e3e87ba732ccd354d18cb75a883efa9b900ea125bfd51`).
The headless preflight used 4 GiB and two vCPUs. QEMU reported a TPM
device and OVMF started the installer DVD's UEFI boot entry. A one-command
answer ISO produced no Windows PE serial marker within 180 seconds.

Stock Lima 2.3.0's Windows answer file bypasses Secure Boot checks, and
its first-logon script fetches OpenSSH before user provisioning can set
up the gateway NIC. The next step is an unattended path that configures
routing before network-dependent provisioning and publishes the guest's
public SSH host key over a trusted channel before the first connection.
Server 2025 includes OpenSSH, which avoids that download for the
evaluation fallback.

### Server evaluation results

The direct QEMU spike used the existing homebox wrapper, confined gateway
and PID-bound relay. It installed Server 2025 Desktop Experience to a
disposable disk. A disposable optical overlay selected Microsoft's signed
no-prompt EFI image from the same ISO. The public ISO was kept intact.

The guest reached first logon with a throwaway local administrator account.
The first attempt needed console assistance. Subsequent runs completed
unattended using a static address on the gateway NIC after Windows DHCP
left it with a link-local address. The bundled OpenSSH service entered
the running state and then terminated unexpectedly (Service Control
Manager event 7034). The scratch bootstrap used the bundled executable
in foreground mode and verified its listener before reporting readiness.
The guest emitted its Ed25519 public key over the private serial channel
and waited for the persisted pin to be acknowledged before enabling SSH.

| Windows check | Result |
|---|---|
| Installation to pinned SSH | 316–329 seconds across unattended runs |
| PowerShell over the relay | 5.1.26100.7462 |
| Git over the relay | 2.56.1.windows.1 |
| Secure Boot and TPM guest checks | Both true |
| Deliberately wrong SSH host key | Rejected |
| Public DNS and HTTPS | Passed |
| TCP to a live host listener, LAN gateway and private-range destination | Denied |
| Public TCP after terminating the gateway | Failed as expected |
| TightVNC 2.8.91 | Guest service on loopback only, with firewall blocks on both guest NICs |
| noVNC 1.7.0 over pinned SSH | Rendered 1280 × 800, authenticated in 253 ms |
| Remote input | Click dismissed the Server Manager dialog, with a framebuffer change in 134 ms |
| Reconnect | A fresh viewer session authenticated in 532 ms and rendered 1280 × 800 |

The desktop verifier routed noVNC's WebSocket directly to an SSH channel
to guest loopback. It opened no host listener. TightVNC generated its
password during the first guest boot. The guest disk, answer media and
test identities were disposable and were removed after testing.

A follow-up test ran the bundled OpenSSH Windows service with an
explicit Administrators/SYSTEM ACL on its host key. The service accepted
the pinned key at first boot. With ordinary automatic startup it did
not return after a reboot. With a SYSTEM startup task waiting for the
private NIC's IPv4 address to become preferred, the service accepted
pinned SSH after 336.7 seconds from installation start and again 64.6
seconds after reboot. The verifier checked the Windows boot timestamp
and confirmed that the service was running after the restart.

The Windows profile installed the pinned Server 2025 media through
Lima and the confined wrapper. Answer media carried the host-generated
Ed25519 key and was unlinked after startup. Lima established its first
pinned SSH session 345 seconds after QEMU started. The app's relay
accepted the same trusted pin. PowerShell 5.1.26100.7462, Git
2.56.1.windows.1, Secure Boot and TPM readiness passed. Windows doctor
passed public HTTPS, the host and LAN canaries, the gateway-only default
route and private gateway denial. The native service returned over the
same app pin 40 seconds after an in-guest restart. A guest-scheduled
HTTPS probe recorded denial after the gateway exited. The verifier read
the result through the pinned relay once the gateway returned.

Two clean opt-in runs took 398.4 and 399.0 seconds from `box new`
through app pinning, including ISO staging. In the first run, Lima
reported startup complete 352 seconds after QEMU started. The refreshed
Windows smoke area passed 10 checks in 448.1 seconds.

The integrated `box desktop --no-open` viewer rendered 1280 × 800 pixels
in 279 ms through the authenticated loopback proxy. Keyboard input
changed the framebuffer in 64 ms, and reloading reconnected in 109 ms.
The native Ubuntu Desktop tab used that same viewer and SSH path and
painted the Windows desktop 5.9–6.1 seconds after Connect.

The wrapper's Ubuntu change tier passed with the doctor run. The
default full suite did not pass. End-to-end and the standalone desktop
viewer checks passed on the retry, but the Linux desktop lifecycle
check timed out waiting for AT-SPI. An additional scoped run passed
Ubuntu boot and doctor, then was interrupted after the simultaneous
Windows install and Linux container smoke exhausted swap. The targeted
confinement, Lima and isolation tests passed after merging main, and
the Darwin arm64 CLI cross-build passed. A macOS guest boot was not run
on this host.

The Linux desktop timeout did not recur when the workloads ran
sequentially. A clean Ubuntu full run on main (`7f9bd8c28ec0`) passed
with 22 passes and two skips. The wrapper branch (`f41738517acd`)
passed all ten checks in `scripts/test.sh full --area desktop`,
including the native file choosers.

The first production full run encountered a stale AT-SPI node after the
Linux guest was deleted. The verifier fix retries transient read errors
within its existing deadline. Its standalone Ubuntu change and scoped
desktop runs passed. The refreshed Windows stack (`aec54048195e`) passed
the Ubuntu change tier with 19 passes and the full tier with 22 passes
and two skips. The macOS arm64 CLI cross-build passed. The Mac host
change tier is pending.

## Windows 11 26H2

On 2026-12-19 the [Microsoft consumer download page](https://www.microsoft.com/en-us/software-download/windows11)
listed Windows 11 26H2. Its English (United States) x64 download was
`Windows11_Client_x64_en-us_26300_9457.iso` (9,047,330,816 bytes).
Microsoft listed SHA-256
`bd4307df32bc8af33b39ccecb1174aeb345386630f89a2b86c7a4e36b55ea650`.
The staged file at `~/.homebox/iso/Win11_26H2_English_x64.iso` matched
that digest, and its UDF directory contained `sources/install.wim`.

The `windows-11` profile selects Windows 11 Pro from that local ISO.
It uses the confined Lima/QEMU launcher, Microsoft-keyed Secure Boot,
a TPM, the private answer disc, and the existing pinned relay and
loopback desktop viewer. The optical overlay uses the signed no-prompt
EFI image from the same pinned ISO. The `windows` profile selects the
Server 2025 evaluation.

The first attempt revealed the Windows 11 region and keyboard prompts.
The answer file now sets those defaults during OOBE. When the guest
lacks OpenSSH Server, provisioning installs the signed Microsoft
[Win32-OpenSSH 10.4 preview](https://github.com/PowerShell/Win32-OpenSSH/releases/tag/10.4.0.0p1-Preview)
MSI after checking its pinned digest and Authenticode signature.
It blocks inbound SSH during installation and configures the
ingress-only listener before removing the temporary block.

A clean install with four vCPUs, 4 GiB of RAM and a 64 GiB disk reached
pinned SSH in 476 seconds from `box new`, including media staging.
Windows reported Pro 26H2, build 26300. Secure Boot, TPM readiness,
the denied host and LAN canaries, public HTTPS and guest-loopback
TightVNC passed. The scoped full run passed 12 steps, including cleanup.

| Windows 11 desktop check | Result |
|---|---|
| `box desktop --no-open` | Rendered 1280 × 800 in 428 ms, accepted keyboard input and reconnected on reload |
| Native Ubuntu Desktop tab on Xvfb | Painted the Windows desktop in 3.5 seconds and accepted keyboard input |
| Other hosts from separate Ubuntu client state on Xvfb | Imported the pinned LAN SSH alias, rendered the desktop in 3.0 seconds, signed in and opened the Windows Start menu |

The remote client used its own disposable SSH agent identity. After
restarting the guest with LAN publishing enabled, the host enrolled the
client's public key while retaining the guest authorized-keys ACL.
The desktop opened through the exported SSH alias. The test also rejected
a different host key and passed doctor with LAN publishing enabled.
Screenshots, recordings and terminal logs are indexed in the local
`sandbox/tickets/windows-11/EVIDENCE.md`. The macOS client viewer
and Mac change tier still need verification on a Mac.
