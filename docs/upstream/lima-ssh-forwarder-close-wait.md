# Draft: Lima SSH forwarder leaves connections in CLOSE_WAIT

> **Unposted draft.** The owner may file this with Lima later. Don't post it
> anywhere without the owner's word.

## Summary

After a client disconnects from a port that Lima forwards to the guest's
sshd, the `limactl hostagent` forwarder receives the close on its host
side but never closes its own connection toward the guest. The host-side
socket stays in `CLOSE_WAIT`, and the guest's sshd session, with its
shell, stays alive until something else ends it.

## Environment

- Lima 2.3.0, `vz` driver, Ubuntu guest
- macOS host on Apple silicon (observed on macOS 27)
- SSH reached through Lima's forward of guest port 22 to a host loopback
  port. In homebox's case a small TCP relay sits in front of that port and
  closes its connection to the forwarder when the laptop's client goes
  away.

The Linux host path doesn't use Lima's forwarder for SSH (it uses a SLIRP
`hostfwd` to a Unix socket), so it hasn't been checked there.

## Steps to reproduce

1. Start an instance and note the forwarded SSH port.
2. Open three interactive SSH sessions through the forwarded port, each
   running a shell.
3. Kill the three SSH clients abruptly (`kill -9`), without a clean SSH
   disconnect.
4. On the host, list the forwarder's sockets (`lsof -nP -p <hostagent pid>`
   or `netstat -an | grep CLOSE_WAIT`).
5. In the guest, list sessions (`who`, `ps -ef | grep sshd`).

## Expected

When the host-side connection closes, the forwarder closes (or
half-closes) its connection to the guest. sshd then sees EOF and ends
the session, so the guest's session count returns to what it was before
step 2.

## Actual

The forwarder's host-side sockets sit in `CLOSE_WAIT`. The guest still
shows the three extra sshd sessions and their shells. They stay open
indefinitely unless sshd's own keepalives drop them.

## Workaround

homebox sets the guest's sshd to `ClientAliveInterval 30` and
`ClientAliveCountMax 4` ([guest/ubuntu/base.sh](../../guest/ubuntu/base.sh)),
so sshd drops an unresponsive client within about two minutes. The
end-to-end check ([e2e/relay_test.go](../../e2e/relay_test.go)) kills
three clients and waits up to 150 s for the guest's session count to
return to its starting value.

## Evidence and confidence

- **Verified (2026-11-22):** homebox first changed its relay to close
  both directions whenever either one ended (commit `9b34396`). The
  end-to-end check still found three extra guest sessions after three
  killed clients. The forwarder's connections were seen in `CLOSE_WAIT` on
  the host, and the dead shells were still running in the guest. Commit
  `c97d279` reverted the relay change and relied on sshd keepalives, and
  the check has passed since.
- **Inferred:** the forwarder's copy loop doesn't propagate EOF (a TCP
  half-close or close) from the host side to the guest side. Nobody has
  read Lima's forwarder code to confirm where.
- **Not checked:** other Lima versions, the QEMU driver, and whether a
  clean SSH disconnect behaves differently from a killed client.
