# GitHub proxy smoke check

Use a disposable Ubuntu VM with the proxy enabled and a private repository that
the host account can read. Run from the host, using the same `gh` login as box.

```sh
BOX=/path/to/box node smoke/github/run.js VM OWNER/REPO
```

The check runs `gh auth status`, `gh repo view`, and `git ls-remote` from the VM.
It hashes the host credential locally and sends only the fingerprint and token
type to the VM. The scan checks files up to 32 MiB in `/etc`, `/home`, `/root`,
and `/tmp`, readable process environments, and up to 16 MiB per readable
region in sampled shell and client processes. The result describes the
sampled surfaces.

Use a fresh private repo for the write check. Clone it over HTTPS, commit and
push to main, push a new branch, and open a pull request with `gh`. Verify
that a non-fast-forward push, branch deletion, and `gh repo delete --yes`
are refused. Leave the repository for the owner.
