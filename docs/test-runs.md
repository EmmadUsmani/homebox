# Local test runs

The [test runner](../scripts/test.sh) appends one row per run. Totals count
runner steps as pass/fail/skip. `scripts/test.sh last` reports default and
partial passes separately. The VM source is recorded for new runs. The
2026-11-27 01:30 UTC duration includes laptop sleep during VM boot.

The [Ubuntu agent factory run](../factory/README.md#verified-guest-runs)
on 2026-11-28 ran separately from the change tier. On an x86-64 Ubuntu
26.04.1 LTS host with a four-CPU, 6 GiB `homebox-smoke` guest, it passed
ten consecutive project health checks and published ten commits in 27m 57s.
The final commit (`ed36dbc31cd7` in the guest project) passed eight Python
tests and HTTP probes. A guest Chromium capture and a Compose persistence
check also passed.

The 2026-11-28 Ubuntu full run at `8918295d5d15` recorded 203 smoke
checks passed, zero failures, and three skips inside the smoke areas.
The separate Android opt-in run used a freshly provisioned 8 GiB guest
with nested KVM. Doctor and the Android smoke APK passed, with a
23-second emulator cold boot. Host browser input
and framebuffer checks require a Chromium sandbox that can start under
AppArmor. The guest could not expose the hardware `perf` cycle counter.
The Linux native viewer and live-VM desktop checks passed. The runner
skipped the Settings publishing, resizing, and repinning UI fixture,
which uses macOS Accessibility. Doctor skipped ICMP against Lima's
built-in gateway because Lima answers it locally.

## Windows 11 on Ubuntu

On 2026-12-19, the scoped Windows 11 run at `f524b9d6ceaf` passed
12 steps, including a fresh unattended install, isolation checks and
cleanup. The preceding `0423d0c2fcdf` run passed its smoke checks after
supplying the firewall rule display name at the console. The first
attempt stopped during setup and also used a temporary path that was
too long for Unix socket tests.

Separate Ubuntu runs verified the Windows desktop in the CLI browser
and the native app. A fresh client state on Xvfb connected to the
Windows 11 guest via its exported LAN SSH alias and verified input
in Other hosts. See the [Windows guest results](spikes/windows-guests.md#windows-11-26h2).

The default Ubuntu change tier at `32da52185f84` passed static checks
and the standalone native desktop checks on both attempts. Fresh Ubuntu
guest provisioning failed at Playwright Chromium with download timeouts
and DNS errors from its download endpoints, so both runs skipped guest
smoke, doctor and the native VM session. Cleanup passed both times.
The scoped full attempt at `35d835accac5` was interrupted when its
desktop lifecycle test started another fresh Ubuntu profile build.
The lifecycle verifier removed its disposable VM. The scoped change run
at `a1a922395cbf` used the saved `homebox-smoke` image and passed all 20
steps, including OS, runtimes, doctor, the live desktop tab and cleanup.
The default fresh-guest change tier remains open.

## Mac to Ubuntu over the LAN

On 2026-11-28, the Mac laptop built and tested `36ebc1c068d0` against
an Ubuntu guest on an Ubuntu host. The SSH listener accepted IPv4.
The hostname resolved to IPv6 on the laptop and those connections were
refused. Five new pinned IPv4 SSH connections running `true` took
133–274 ms (median 134 ms).

In the Mac app, Other hosts showed the VM as Reachable with live guest
readings. Terminal opened a shell and Files listed and opened a UTF-8
fixture. A separate alias with a deliberately unresolvable hostname showed
Unreachable. The app used installer-format SSH config and a disposable agent
for the test identity.

Desktop Connect rendered Xfce over the LAN in 1.17 s from a stopped desktop
service and about 0.64 s with the service running. A command typed in the
viewer created a guest file, confirmed by a fresh SSH check in 0.21 s. That
measurement includes the SSH check. Leaving the tab and reconnecting reopened
the Xfce session. The laptop CLI requires host-local VM state, so the
`box desktop` browser and browser reload paths were unverified in this run.

## Homebox inside Homebox on Ubuntu

On 2026-11-28, the [box-in-box spike](spikes/box-in-box.md) ran at
`a431b53` on x86-64 Ubuntu. The outer VM built Homebox and passed
`go test ./...` in 5.71 s. The inner VM used nested KVM, accepted SSH
15.74 s after the start of fresh provisioning, and compiled and ran a
C program. Inner doctor reported 90 passes, two ICMP failures caused
by overlapping IPv4 addresses, and two skips.

## GitHub push verifier on Ubuntu

On 2026-12-21, the Ubuntu host (24 logical CPUs) ran merge `5daac77` with a
`--github` VM that an agent loop pushes from.

- **Linux test:** `TestGitWorkerAddressSpace` passed. The verifier's
  `VmSize` after verifying a pack was 1,373,828 KiB under the 2,097,152 KiB
  limit.
- **Fresh worker:** an idle worker used 1,439,436 KiB with 5 threads. Before
  the fix, an idle worker used 2,089,044 KiB with 12 threads.
- **Recovery:** after the worker was killed with `SIGKILL`, the next push
  started a fresh worker and returned 200 without a VM restart.
- **Large push:** a 2 MiB push with Git's default 1 MiB `http.postBuffer`
  went through. Git sent the flush-only probe and then the chunked push; both
  returned 200. The throwaway branch was deleted afterwards.

## GitHub trust mode on Ubuntu

On 2026-12-21, the Ubuntu host ran `1b48d24`. The `games` VM's host
credential is a fine-grained token limited to one repository, with Contents
read and write. The repository has a ruleset blocking force-pushes and
deletion of `main`. The gateway logged `"mode":"trust"` and started no Git
verifier processes. These checks ran from a temporary clone in the guest:

- **Guest credential:** `gh auth token` returned only the placeholder.
- **Unlisted API call:** `GET /repos/OWNER/REPO/rulesets` returned the
  ruleset. Strict mode doesn't allow that route.
- **Token scope:** another private repository of the same account returned
  404.
- **Branches:** a new branch push and a force-push to that branch were
  forwarded. Neither branch was protected.
- **Workflows:** a push adding `.github/workflows/t.yml` was rejected by
  GitHub: "refusing to allow a Personal Access Token to create or update
  workflow".
- **Branch deletion:** deleting the temporary branch was forwarded and
  succeeded. Only `main` remained.
- **Download:** a latest-release download returned 200 with the full file.
- **Logs:** the token's first 24 characters didn't appear in the gateway log.

The `main` ruleset wasn't tested with a real force-push, to avoid rewriting
the branch if the rule had failed. GitHub reports the `non_fast_forward` and
`deletion` rules on `main`.

## Runner history

| UTC time | Commit | Dirty | Host model | OS | Tier | Scope | Areas | Result | Pass/Fail/Skip | Duration | VM source |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 2026-11-26T21:40:18.519Z | 0dd064dde43f | yes | Mac14,10 | 27.2.1 | batch | partial | os | FAIL | 8/1/0 | 364.6s | — |
| 2026-11-26T21:44:13.706Z | 0dd064dde43f | yes | Mac14,10 | 27.2.1 | full | partial | gui | FAIL | 8/1/0 | 378.4s | — |
| 2026-11-26T21:46:19.122Z | 001760c43cf3 | yes | Mac14,10 | 27.2.1 | batch | partial | os | PASS | 9/0/0 | 349.8s | — |
| 2026-11-26T21:46:20.244Z | 001760c43cf3 | yes | Mac14,10 | 27.2.1 | change | default | os, runtimes | FAIL | 9/1/0 | 392.6s | — |
| 2026-11-26T21:50:08.041Z | d80187b2e538 | yes | Mac14,10 | 27.2.1 | full | partial | gui | PASS | 9/0/0 | 350.9s | — |
| 2026-11-26T21:53:20.628Z | fec775e2e194 | yes | Mac14,10 | 27.2.1 | change | default | os, runtimes | FAIL | 9/1/0 | 349.6s | — |
| 2026-11-26T21:59:18.681Z | d44d294488cb | yes | Mac14,10 | 27.2.1 | change | default | os, runtimes | PASS | 10/0/0 | 325.9s | — |
| 2026-11-26T22:54:52.662Z | 81d775ab302c | yes | Mac14,10 | 27.2.1 | batch | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | FAIL | 15/1/1 | 1248.6s | — |
| 2026-11-26T23:03:39.171Z | 89d8dd080947 | no | Mac14,10 | 27.2.1 | full | partial | containers | PASS | 9/0/0 | 523.6s | — |
| 2026-11-26T23:09:22.914Z | f9db8e3bbd8c | no | Mac14,10 | 27.2.1 | full | partial | gui | PASS | 9/0/0 | 343.6s | — |
| 2026-11-26T23:31:03.686Z | f9db8e3bbd8c | no | Mac14,10 | 27.2.1 | batch | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 17/0/0 | 1299.3s | — |
| 2026-11-26T23:39:38.273Z | f9db8e3bbd8c | no | Mac14,10 | 27.2.1 | change | default | containers, gui, native, newsdigest, os, runtimes, services | PASS | 14/0/1 | 514.5s | — |
| 2026-11-26T23:45:41.330Z | c518f9c8735a | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 4/0/0 | 3.1s | — |
| 2026-11-27T00:33:23.661Z | 3f7001a8059f | no | Mac14,10 | 27.2.1 | change | partial | os | FAIL | 7/1/1 | 210.8s | smoke-archive-check from ~/homebox-images/homebox-smoke-check-20261126.hbimg.gz (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T00:41:21.693Z | d703e35e795d | no | Mac14,10 | 27.2.1 | change | partial | os | PASS | 9/0/0 | 390.3s | smoke-archive-check from ~/homebox-images/homebox-smoke-check-20261126.hbimg.gz (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T01:30:52.125Z | 8659f1cbbb32 | no | Mac14,10 | 27.2.1 | change | partial | os, runtimes, doctor | PASS | 11/0/0 | 3338.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T01:42:11.355Z | 53105a9b2018 | no | Mac14,10 | 27.2.1 | change | partial | os, runtimes, doctor | PASS | 11/0/0 | 655.0s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T01:56:12.283Z | 6c63fbcdb82c | no | Mac14,10 | 27.2.1 | change | partial | os, runtimes, doctor | PASS | 11/0/0 | 685.4s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T01:59:31.519Z | be456086706d | no | Mac14,10 | 27.2.1 | change | partial | os, runtimes, doctor | PASS | 11/0/0 | 198.4s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T02:04:12.995Z | be456086706d | yes | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 9/0/0 | 160.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-27T02:05:26.732Z | be456086706d | no | Mac14,10 | 27.2.1 | change | partial | doctor | PASS | 9/0/0 | 355.1s | homebox-smoke from ~/homebox-images/homebox-smoke-check-20261126.hbimg.gz (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T03:30:51.775Z | adfe886abda3 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 4/0/0 | 9.2s | — |
| 2026-11-28T04:36:03.035Z | e0ddbedfe4ec | no | Mac14,10 | 27.2.1 | full | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 20/3/1 | 2504.2s | fresh |
| 2026-11-28T05:02:15.801Z | 1de9a8577d20 | no | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 13/2/0 | 355.9s | fresh |
| 2026-11-28T05:26:22.303Z | 07937da1852f | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | PASS | 12/0/0 | 1066.3s | fresh |
| 2026-11-28T05:42:01.904Z | e26dc3c492f3 | no | Mac14,10 | 27.2.1 | change | partial | desktop | FAIL | 10/1/0 | 191.3s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T05:54:43.253Z | c714943edddd | yes | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 10/2/0 | 321.8s | fresh |
| 2026-11-28T06:22:46.829Z | e7893e83d97a | no | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 14/1/0 | 417.6s | fresh |
| 2026-11-28T06:26:07.476Z | f4f19f6b665d | no | Mac14,10 | 27.2.1 | change | default | desktop | FAIL | 10/1/0 | 193.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T06:41:47.339Z | 063afafa5505 | no | Mac14,10 | 27.2.1 | change | default | desktop | PASS | 11/0/0 | 183.5s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T06:47:26.810Z | f3eecf9bc401 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 12.1s | — |
| 2026-11-28T06:48:41.524Z | 2af577cac94d | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | PASS | 14/0/1 | 322.2s | fresh |
| 2026-11-28T06:49:46.265Z | 063afafa5505 | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 15/0/0 | 478.9s | fresh |
| 2026-11-28T06:52:16.674Z | c714943edddd | yes | Mac14,10 | 27.2.1 | batch | partial | os, doctor | PASS | 10/0/0 | 411.4s | fresh |
| 2026-11-28T06:52:30.246Z | 071b81581eaa | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 7.7s | — |
| 2026-11-28T06:54:15.000Z | f867ec195605 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 11/0/0 | 548.5s | fresh |
| 2026-11-28T06:55:41.618Z | 063afafa5505 | no | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 14/1/0 | 355.3s | fresh |
| 2026-11-28T07:01:20.750Z | f867ec195605 | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor | PASS | 9/0/0 | 416.6s | fresh |
| 2026-11-28T07:01:54.442Z | 5debd0e0a5c3 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 4/0/0 | 6.5s | — |
| 2026-11-28T07:02:47.750Z | 928541e1e395 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 7.3s | — |
| 2026-11-28T07:03:02.414Z | 0fa36e510d7b | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 15/0/0 | 388.7s | fresh |
| 2026-11-28T07:09:32.813Z | 601d1b50aae6 | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | PASS | 10/0/0 | 1033.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T07:09:45.465Z | 0fa36e510d7b | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 15/0/0 | 403.0s | fresh |
| 2026-11-28T07:16:48.094Z | 0fa36e510d7b | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 15/0/0 | 422.5s | fresh |
| 2026-11-28T07:17:40.952Z | 765ff4798484 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 23/0/1 | 1674.9s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T07:19:21.923Z | 155f20f93dd5 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | FAIL | 8/2/3 | 256.2s | fresh |
| 2026-11-28T07:19:56.190Z | 0fa36e510d7b | no | Mac14,10 | 27.2.1 | change | default | desktop | PASS | 11/0/0 | 188.0s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T07:22:48.304Z | ee08b9eed107 | no | Mac14,10 | 27.2.1 | batch | partial | e2e | PASS | 6/0/0 | 795.4s | — |
| 2026-11-28T07:23:40.128Z | 49c67f72ebf9 | no | Mac14,10 | 27.2.1 | change | default | desktop | PASS | 12/0/0 | 197.3s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T07:27:59.016Z | b0ce3cf83b46 | no | Mac14,10 | 27.2.1 | batch | partial | os | PASS | 10/0/0 | 338.0s | fresh |
| 2026-11-28T07:28:26.166Z | 3ad5cea4d641 | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor | PASS | 11/0/0 | 333.9s | fresh |
| 2026-11-28T07:30:33.488Z | 49c67f72ebf9 | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 16/0/0 | 413.3s | fresh |
| 2026-11-28T07:33:12.327Z | 765ff4798484 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 23/0/0 | 905.6s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T07:34:28.701Z | 92fe09f48cdd | no | Mac14,10 | 27.2.1 | change | default | desktop | PASS | 12/0/0 | 203.6s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T07:46:00.064Z | c90c74810834 | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor | PASS | 11/0/0 | 351.3s | fresh |
| 2026-11-28T07:48:04.079Z | 765ff4798484 | no | MS-7D31 | Ubuntu 26.04.1 LTS | batch | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 17/0/0 | 891.7s | fresh |
| 2026-11-28T07:48:48.235Z | 7f3fa4a991cf | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | FAIL | 10/1/0 | 803.5s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T07:54:37.303Z | 96fac58983b3 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | FAIL | 12/1/0 | 745.7s | fresh |
| 2026-11-28T08:03:37.754Z | 6bc4a86c50a3 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | services, doctor, e2e, desktop | PASS | 18/0/1 | 864.5s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T08:07:47.348Z | 0626d22750ea | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor, e2e | PASS | 12/0/0 | 1132.2s | fresh |
| 2026-11-28T08:11:37.512Z | b71e70296e5a | no | x64 | n/a | change | default | android, doctor | FAIL | 5/1/0 | 9.0s | — |
| 2026-11-28T08:11:49.895Z | a58cd1797020 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | PASS | 13/0/0 | 1029.5s | fresh |
| 2026-11-28T08:12:23.986Z | 07beebbe9a32 | no | x64 | n/a | change | default | android, doctor | FAIL | 5/1/0 | 4.9s | — |
| 2026-11-28T08:12:56.338Z | 77154b81d5f9 | no | Mac14,10 | 27.2.1 | batch | partial | e2e | PASS | 6/0/0 | 731.7s | — |
| 2026-11-28T08:13:33.508Z | bdc9b295b125 | no | x64 | n/a | change | default | android, doctor | FAIL | 5/1/0 | 5.0s | — |
| 2026-11-28T08:17:54.136Z | 7d2dc7f252c8 | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | FAIL | 10/1/0 | 585.4s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T08:18:12.309Z | cd361fc2635c | no | Mac14,10 | 27.2.1 | change | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 19/1/1 | 766.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T08:28:08.552Z | 8106457ae66a | no | Mac14,10 | 27.2.1 | batch | partial | e2e | PASS | 6/0/0 | 788.2s | — |
| 2026-11-28T08:41:09.996Z | 367c23b7d9f7 | no | Mac14,10 | 27.2.1 | change | default | e2e | PASS | 6/0/0 | 777.5s | — |
| 2026-11-28T08:58:40.222Z | 76ac329bd0e7 | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor, e2e | PASS | 12/0/0 | 1050.2s | fresh |
| 2026-11-28T09:03:10.856Z | 5be7c55faf1f | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor, e2e | PASS | 11/0/0 | 717.9s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T09:11:46.265Z | d2419b4dc947 | no | Mac14,10 | 27.2.1 | change | default | e2e | PASS | 6/0/0 | 781.2s | — |
| 2026-11-28T09:14:26.827Z | 5be7c55faf1f | no | MS-7D31 | Ubuntu 26.04.1 LTS | batch | partial | os, doctor, e2e | PASS | 12/0/0 | 675.9s | fresh |
| 2026-11-28T08:18:31.301Z | 77154b81d5f9 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 12/0/0 | 334.8s | fresh |
| 2026-11-28T08:24:55.875Z | 1d7b34045c1e | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 12/0/0 | 318.8s | fresh |
| 2026-11-28T08:26:43.713Z | 006e9c5e9902 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | android, doctor | PASS | 10/0/1 | 338.7s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T08:33:19.976Z | 006e9c5e9902 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android | PASS | 11/0/0 | 394.1s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T08:33:24.392Z | db5e415ffab2 | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | PASS | 11/0/0 | 916.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T08:36:58.200Z | 006e9c5e9902 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android | PASS | 11/0/0 | 217.0s | fresh |
| 2026-11-28T08:37:24.579Z | 1d7b34045c1e | no | Mac14,10 | 27.2.1 | batch | partial | e2e | PASS | 6/0/0 | 748.5s | — |
| 2026-11-28T08:38:23.727Z | 295bcad96c9e | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | PASS | 13/0/0 | 1071.5s | fresh |
| 2026-11-28T08:49:16.914Z | 6e10b577bd50 | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | PASS | 11/0/0 | 910.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T08:50:36.032Z | 5bf68adbcf20 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | android, doctor | PASS | 10/0/1 | 622.2s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T08:52:27.995Z | 9aba63bdcca5 | no | Mac14,10 | 27.2.1 | change | partial | doctor | PASS | 10/0/0 | 170.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T08:57:08.583Z | de40f5fd8483 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | PASS | 13/0/0 | 1016.1s | fresh |
| 2026-11-28T09:16:30.655Z | 86dcbcb53521 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor, e2e | PASS | 13/0/0 | 1112.0s | fresh |
| 2026-11-28T09:19:30.205Z | b57e5254f3d4 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 5/0/0 | 8.7s | — |
| 2026-11-28T09:29:42.839Z | d2419b4dc947 | no | Mac14,10 | 27.2.1 | batch | partial | os, doctor, e2e | PASS | 12/0/0 | 1076.5s | fresh |
| 2026-11-28T09:31:00.832Z | 413d9227ac10 | no | Mac14,10 | 27.2.1 | change | default | doctor, e2e | PASS | 11/0/0 | 908.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T09:31:45.427Z | 354ab6f29d92 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | FAIL | 4/1/0 | 25.2s | — |
| 2026-11-28T09:32:50.784Z | 354ab6f29d92 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 5/0/0 | 18.3s | — |
| 2026-11-28T09:33:59.415Z | 3a0f788ac4d6 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android | FAIL | 10/1/0 | 900.3s | fresh |
| 2026-11-28T09:40:51.520Z | 6e64762860b9 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 5/0/0 | 9.2s | — |
| 2026-11-28T09:41:54.614Z | e5a25e3836da | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | android, doctor | FAIL | 6/1/2 | 30.3s | — |
| 2026-11-28T09:42:47.708Z | cc2f6ffa0589 | no | Mac14,10 | 27.2.1 | change | default | e2e | PASS | 6/0/0 | 723.3s | — |
| 2026-11-28T09:48:50.623Z | e5a25e3836da | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | android, doctor | PASS | 10/0/1 | 402.3s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T10:03:09.008Z | e5a25e3836da | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android | FAIL | 10/1/0 | 828.3s | fresh |
| 2026-11-28T10:05:30.437Z | e005109290d6 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 5/0/0 | 8.8s | — |
| 2026-11-28T10:07:24.546Z | 7336928b968a | yes | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 5/0/0 | 8.4s | — |
| 2026-11-28T10:03:28.243Z | 6a31e8a16723 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 12.0s | — |
| 2026-11-28T10:08:32.165Z | 6a31e8a16723 | no | Mac14,10 | 27.2.1 | change | partial | gui, doctor | PASS | 10/0/0 | 303.8s | fresh |
| 2026-11-28T10:07:45.447Z | 085e17158d73 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android | PASS | 11/0/0 | 226.2s | fresh |
| 2026-11-28T10:12:28.266Z | e2e2088f9f23 | no | Mac14,10 | 27.2.1 | change | default | android, doctor | PASS | 10/0/1 | 172.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T10:22:13.381Z | 8c1ea0760244 | no | Mac14,10 | 27.2.1 | full | default | containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 24/0/1 | 2288.4s | fresh |
| 2026-11-28T10:25:49.348Z | ec9a8620b89f | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 7.0s | — |
| 2026-11-28T10:27:46.000Z | f553ddefbe2a | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 7.0s | — |
| 2026-11-28T10:26:30.628Z | 110f97d9014d | yes | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 11.7s | — |
| 2026-11-28T10:27:29.257Z | 5d68a8e259a0 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 5/0/0 | 7.0s | — |
| 2026-11-28T10:27:54.239Z | 5d68a8e259a0 | no | Mac14,10 | 27.2.1 | change | partial | ios | PASS | 5/0/1 | 7.0s | — |
| 2026-11-28T10:30:14.622Z | 8715a2a5e857 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 8.7s | — |
| 2026-11-28T10:43:24.154Z | 0d608e28cbcf | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 6.9s | — |
| 2026-11-28T10:55:12.613Z | 0d608e28cbcf | no | Mac14,10 | 27.2.1 | change | partial | ios | PASS | 11/0/0 | 736.1s | fresh macOS |
| 2026-11-28T10:41:36.961Z | 8918295d5d15 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 24/0/2 | 1665.7s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T10:45:23.428Z | 8918295d5d15 | yes | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android, doctor | PASS | 12/0/0 | 218.1s | fresh |
| 2026-11-28T10:56:31.221Z | d3f825cf7061 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 7.6s | — |
| 2026-11-28T11:02:20.571Z | 556bb896c8bd | yes | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 11/1/1 | 176.1s | fresh |
| 2026-11-28T11:04:31.179Z | be400e61c8ff | no | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 11/1/1 | 130.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T11:06:32.675Z | 556bb896c8bd | yes | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 9.8s | — |
| 2026-11-28T11:13:14.096Z | 1c7868e74d0a | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 7.4s | — |
| 2026-11-28T11:04:49.408Z | 442abe519242 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | FAIL | 9/1/0 | 487.0s | — |
| 2026-11-28T11:06:36.460Z | a4ed96863389 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | FAIL | 9/1/0 | 106.8s | — |
| 2026-11-28T11:13:53.823Z | eff5d0c5e702 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | PASS | 10/0/0 | 436.4s | GUI profile base |
| 2026-11-28T11:18:18.492Z | 08b929525a4c | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | FAIL | 5/1/0 | 9.0s | — |
| 2026-11-28T11:18:36.621Z | 80762d67a7a4 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 6/0/0 | 8.3s | — |
| 2026-11-28T11:36:27.903Z | 508d2b804471 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor | PASS | 11/0/0 | 621.2s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T11:20:56.870Z | 4d9097a3b66d | no | Mac14,10 | 27.2.1 | full | partial | desktop | FAIL | 16/1/0 | 383.1s | fresh |
| 2026-11-28T11:25:45.521Z | c59324f85391 | no | Mac14,10 | 27.2.1 | full | partial | desktop | PASS | 17/0/0 | 276.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T11:42:58.947Z | 76c1387e8742 | yes | Mac14,10 | 27.2.1 | change | default | doctor, desktop | PASS | 14/0/0 | 218.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T11:48:59.977Z | f34e97bc6255 | no | Mac14,10 | 27.2.1 | batch | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 19/0/1 | 1273.6s | fresh |
| 2026-11-28T21:08:25.663Z | 36f1ab0943c8 | yes | Mac14,10 | 27.2.1 | change | default | gui, services, doctor | PASS | 13/0/0 | 229.5s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T21:13:29.242Z | 73e1218bebe3 | no | Mac14,10 | 27.2.1 | change | default | gui, services, doctor | PASS | 13/0/0 | 229.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T21:28:04.861Z | 9dd0ec7ce7f0 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 12.9s | — |
| 2026-11-28T21:29:23.452Z | 1535dd5bb3e0 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 6/0/0 | 17.1s | — |
| 2026-11-28T21:30:32.066Z | 6a0de2e8b44d | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 12.9s | — |
| 2026-11-28T21:37:51.195Z | 36ebc1c068d0 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 13.1s | — |
| 2026-11-28T21:39:27.645Z | 36ebc1c068d0 | yes | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 8.1s | — |
| 2026-11-28T21:54:48.940Z | d64285e967c1 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 13.0s | — |
| 2026-11-28T21:52:40.159Z | f525683e0c77 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 6/0/0 | 9.1s | — |
| 2026-11-28T22:02:24.555Z | 92158ef0ef61 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 11.8s | — |
| 2026-11-28T22:00:28.759Z | b371e2fac4f1 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor, desktop | PASS | 17/0/0 | 364.8s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-28T22:05:47.547Z | 5fbe55a1fe94 | no | Mac14,10 | 27.2.1 | change | default | doctor, desktop | PASS | 14/0/0 | 219.4s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-28T22:08:45.583Z | 9c1d23604d34 | yes | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 12.4s | — |
| 2026-11-28T23:50:23.112Z | ca8738a125d6 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 12.6s | — |
| 2026-11-29T00:09:51.402Z | ba7c0e644ada | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 13/0/0 | 331.5s | fresh |
| 2026-11-29T00:17:46.781Z | 7975430916ab | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 13/0/0 | 455.8s | fresh |
| 2026-11-29T00:23:58.187Z | 5d263abc9674 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 13/0/0 | 368.1s | fresh |
| 2026-11-29T01:14:55.427Z | a853c78d11c5 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 13/0/0 | 445.1s | fresh |
| 2026-11-28T23:54:51.243Z | ab12a5e690b0 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 11.5s | — |
| 2026-11-29T00:18:23.699Z | faa89299bf95 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 11/0/0 | 174.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T00:32:18.643Z | d07ade27f4cf | no | Mac14,10 | 27.2.1 | change | default | doctor, desktop | FAIL | 13/1/0 | 218.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T00:38:11.726Z | d07ade27f4cf | no | Mac14,10 | 27.2.1 | change | default | doctor, desktop | FAIL | 13/1/0 | 219.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T01:23:44.324Z | 189f655215ff | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 24/1/2 | 2732.5s | fresh |
| 2026-11-29T01:28:01.878Z | b142d5f81435 | no | Mac14,10 | 27.2.1 | change | default | doctor, desktop | FAIL | 13/1/0 | 234.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T01:33:28.873Z | ca68d4510f6a | no | Mac14,10 | 27.2.1 | change | default | doctor, desktop | PASS | 14/0/0 | 220.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T02:16:35.721Z | ca68d4510f6a | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 23/2/2 | 2577.8s | fresh |
| 2026-11-29T02:29:12.876Z | 97d4fda677b7 | no | Mac14,10 | 27.2.1 | change | partial | doctor | PASS | 11/0/0 | 172.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-11-29T00:02:41.743Z | 121763ba4a49 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor | PASS | 11/0/0 | 367.5s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-29T00:17:18.973Z | 121763ba4a49 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 10/2/9 | 877.2s | — |
| 2026-11-29T00:48:36.975Z | 4d73017015e0 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | android, containers, gui, native, newsdigest, os, runtimes, services, doctor | FAIL | 11/7/1 | 635.1s | fresh |
| 2026-11-29T01:56:33.995Z | f41738517acd | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | PASS | 10/0/0 | 445.1s | GUI profile base |
| 2026-11-29T01:49:08.104Z | 7f9bd8c28ec0 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 22/0/2 | 2073.1s | fresh |
| 2026-11-29T02:21:24.890Z | 7944417d4e27 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor | PASS | 11/0/0 | 343.8s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-29T02:48:33.134Z | 9abcd3b14a0e | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | windows | PASS | 10/0/0 | 447.2s | fresh |
| 2026-11-29T02:53:03.180Z | 9abcd3b14a0e | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | os, runtimes, doctor, desktop | PASS | 19/0/0 | 253.4s | fresh |
| 2026-11-29T03:31:51.604Z | 9abcd3b14a0e | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | FAIL | 21/1/2 | 2328.4s | fresh |
| 2026-11-29T03:52:15.440Z | aec54048195e | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | windows | PASS | 10/0/0 | 448.1s | fresh |
| 2026-11-29T03:56:45.044Z | aec54048195e | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | os, runtimes, doctor, desktop | PASS | 19/0/0 | 251.7s | fresh |
| 2026-11-29T04:34:40.191Z | aec54048195e | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e, desktop | PASS | 22/0/2 | 2275.1s | fresh |
| 2026-11-29T03:38:56.480Z | 93ffbb28c3f8 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | PASS | 10/0/0 | 421.3s | GUI profile base |
| 2026-11-29T03:44:47.322Z | 93ffbb28c3f8 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | desktop | PASS | 16/0/0 | 350.8s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-11-29T04:41:30.316Z | 049d7f6580ce | no | Mac14,10 | 27.2.1 | change | partial | doctor | PASS | 11/0/0 | 271.9s | fresh |
| 2026-12-03T18:25:03.958Z | 26f9c473540e | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 22.2s | — |
| 2026-12-19T17:50:33.885Z | 90d617e3634a | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 17.8s | — |
| 2026-12-19T19:43:44.708Z | 0e6279d7e49b | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 13.0s | — |
| 2026-12-19T19:43:44.708Z | 0e6279d7e49b | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 6/0/0 | 13.0s | — |
| 2026-12-19T21:03:33.833Z | 8e71a3e3e7b1 | yes | MS-7D31 | Ubuntu 26.04.1 LTS | change | partial | desktop | PASS | 17/0/0 | 139.1s | base-ubuntu test image store (disk SHA-256 f511cb5b3eb40a44b8d986931bfe59eb92618a9a04eefd2723288d530edae29d) |
| 2026-12-19T21:10:26.644Z | 8a4a901a2768 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | desktop | PASS | 11/0/0 | 406.3s | GUI profile base |
| 2026-12-19T21:13:11.238Z | 8a4a901a2768 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | desktop | PASS | 17/0/0 | 157.5s | base-ubuntu test image store (disk SHA-256 f511cb5b3eb40a44b8d986931bfe59eb92618a9a04eefd2723288d530edae29d) |
| 2026-12-19T21:36:16.190Z | 8b7af299c141 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/1 | 12.4s | — |
| 2026-12-19T21:36:16.190Z | 8b7af299c141 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/1 | 12.4s | — |
| 2026-12-19T23:42:04.418Z | 1117a651dd6e | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.4s | — |
| 2026-12-19T23:42:04.418Z | 1117a651dd6e | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.4s | — |
| 2026-12-19T23:58:53.116Z | 5e34548ea6f4 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 13.1s | — |
| 2026-12-19T23:58:53.116Z | 5e34548ea6f4 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 13.1s | — |
| 2026-12-20T01:33:48.718Z | 48a5ebd2d6ea | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.5s | — |
| 2026-12-20T02:17:33.238Z | c9c2cde68b88 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | os, runtimes, doctor | PASS | 14/0/0 | 236.6s | fresh |
| 2026-12-20T02:17:52.214Z | adf4383d9592 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.9s | — |
| 2026-12-20T02:28:06.189Z | 771fc846dad5 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.1s | — |
| 2026-12-20T02:44:00.205Z | aae0c973fc83 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 12.6s | — |
| 2026-12-20T02:52:21.797Z | 4f3b3fce8246 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 13.6s | — |
| 2026-12-20T02:58:08.377Z | 90740b261e17 | no | Mac14,10 | 27.2.1 | change | default | static | PASS | 7/0/0 | 11.4s | — |
| 2026-12-20T02:35:26.708Z | f06d67bc49eb | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 165.3s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T03:12:53.982Z | f06d67bc49eb | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 19/0/3 | 2247.2s | fresh |
| 2026-12-20T02:27:33.705Z | eda6e5381d79 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 170.0s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T03:09:01.768Z | eda6e5381d79 | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 19/0/3 | 2488.0s | fresh |
| 2026-12-20T03:15:38.051Z | 314138e66e6d | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 172.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T04:17:07.955Z | 314138e66e6d | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | FAIL | 18/1/3 | 3686.8s | fresh |
| 2026-12-20T04:43:12.541Z | 7e9a3cb751c4 | no | Mac14,10 | 27.2.1 | full | partial | runtimes | PASS | 12/0/0 | 486.2s | fresh |
The [sleep and resume spike](spikes/sleep-resume.md) ran its VM checks
separately from the static Ubuntu change tier. The initial change runs
hit Unix socket path length limits and a procfs path rejected by the
Landlock fixture. The passing run used a short project-local symlink to
the same private test directory.
| 2026-12-20T01:50:51.318Z | 1231debb5c59 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | FAIL | 6/1/0 | 19.9s | — |
| 2026-12-20T01:51:20.054Z | 1231debb5c59 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | FAIL | 6/1/0 | 8.3s | — |
| 2026-12-20T01:51:46.353Z | 1231debb5c59 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | FAIL | 6/1/0 | 11.1s | — |
| 2026-12-20T01:52:20.754Z | 1231debb5c59 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | static | PASS | 7/0/0 | 10.9s | — |
| 2026-12-20T02:02:18.484Z | 1c15b8731aac | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | doctor, desktop | PASS | 18/0/0 | 157.1s | lane-desktop-ubuntu from the isolated GUI fixture store (disk SHA-256 352ce9e8704954866335413853207dafb11282b4766ce4e084147555e12a9f0f) |
| 2026-12-20T03:41:31.662Z | 6de3824b5756 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/1 | 173.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T03:41:31.662Z | 6de3824b5756 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/1 | 173.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T02:10:00.102Z | 94a278f48927 | yes | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | windows | FAIL | 8/2/1 | 1670.5s | fresh |
| 2026-12-20T02:23:43.204Z | 0423d0c2fcdf | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | windows | PASS | 11/0/0 | 774.1s | fresh |
| 2026-12-20T02:42:10.985Z | f524b9d6ceaf | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | windows | PASS | 12/0/0 | 531.2s | fresh |
| 2026-12-20T03:19:20.265Z | 32da52185f84 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | os, runtimes, doctor, desktop | FAIL | 13/1/4 | 2193.2s | fresh |
| 2026-12-20T04:13:51.056Z | 32da52185f84 | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | default | os, runtimes, doctor, desktop | FAIL | 13/1/4 | 3223.9s | fresh |
| 2026-12-20T04:17:21.215Z | 35d835accac5 | no | MS-7D31 | Ubuntu 26.04.1 LTS | full | partial | doctor, desktop | FAIL | 10/2/0 | 123.8s | — |
| 2026-12-20T04:25:09.964Z | a1a922395cbf | no | MS-7D31 | Ubuntu 26.04.1 LTS | change | partial | os, runtimes, doctor, desktop | PASS | 20/0/0 | 431.9s | homebox-smoke from ~/.homebox (disk SHA-256 424f1ab36dfd5d96801e3929a4897fee8dfd82a628efb38de8ede13e55e7e508) |
| 2026-12-20T04:32:48.014Z | 6072d762c5ef | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 14/0/1 | 315.2s | fresh |
| 2026-12-20T04:32:48.014Z | 6072d762c5ef | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 14/0/1 | 315.2s | fresh |
| 2026-12-20T04:48:18.729Z | b4f866145d76 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 175.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T04:48:18.729Z | b4f866145d76 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 175.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T04:53:56.082Z | 3d379d7749d6 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 14/0/0 | 309.9s | fresh |
| 2026-12-20T04:53:56.082Z | 3d379d7749d6 | no | Mac14,10 | 27.2.1 | change | default | os, runtimes, doctor | PASS | 14/0/0 | 309.9s | fresh |
| 2026-12-20T03:37:00.301Z | 5b035ab1f93d | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 174.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T03:41:21.294Z | 5b035ab1f93d | no | Mac14,10 | 27.2.1 | full | partial | android, containers, native, newsdigest, os, runtimes, services, doctor, e2e | FAIL | 7/2/0 | 246.7s | — |
| 2026-12-20T04:35:00.817Z | 5b035ab1f93d | no | Mac14,10 | 27.2.1 | full | partial | android, containers, native, newsdigest, os, runtimes, services, doctor, e2e | FAIL | 16/2/2 | 1695.5s | fresh |
| 2026-12-20T05:00:41.256Z | 5b035ab1f93d | no | Mac14,10 | 27.2.1 | full | partial | android, containers, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 18/0/2 | 1486.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T05:06:50.382Z | c6f24098b049 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 172.2s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-20T05:42:58.578Z | c6f24098b049 | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | PASS | 19/0/3 | 2165.1s | fresh |
| 2026-12-20T05:48:11.740Z | 2f3ccccbd1df | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 172.6s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T02:19:51.044Z | d413388bba31 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 170.3s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T03:13:12.518Z | b049f7fd6499 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 172.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T03:21:53.083Z | 5daac7754b71 | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 172.8s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T03:54:05.229Z | d3983aeff6d5 | no | Mac14,10 | 27.2.1 | change | default | doctor | FAIL | 10/1/1 | 16.7s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T03:54:23.622Z | d3983aeff6d5 | no | Mac14,10 | 27.2.1 | change | default | doctor | FAIL | 10/1/1 | 10.6s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
| 2026-12-21T04:27:08.244Z | 7ab727880afb | no | Mac14,10 | 27.2.1 | full | default | android, containers, gui, native, newsdigest, os, runtimes, services, doctor, e2e | FAIL | 18/1/3 | 3889.5s | fresh |
| 2026-12-21T04:35:15.075Z | 7ab727880afb | no | Mac14,10 | 27.2.1 | full | partial | runtimes | PASS | 12/0/0 | 462.0s | fresh |
| 2026-12-21T04:38:06.600Z | 0c7fe872f24d | no | Mac14,10 | 27.2.1 | change | default | doctor | PASS | 12/0/0 | 171.1s | homebox-smoke from ~/.homebox (disk SHA-256 8ce466a4b8e0245c4c1b365237decca45acf25992f311bbe9c3011f601ac9cc0) |
