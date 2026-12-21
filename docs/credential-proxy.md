# Credential proxy design

Phase 3 starts with GitHub on macOS and Linux hosts. Opted-in VMs can use the
host's GitHub identity through a host-side proxy. The GitHub credential
stays outside the guest. The
[phase 3 exit check](plan.md#phases) also covers the independent
[Claude Code and Codex opt-ins](#experimental-agent-proxies).

## Routing and trust

Use the existing [per-VM gateway](architecture.md#networking-and-isolation-macos).
For an opted-in VM, route the two public names `github.com` and
`api.github.com` to gateway-owned addresses and serve their TCP port 443 in
gVisor netstack. Box configures name resolution for these two names in the guest.
Other destinations keep the normal public egress path. The synthetic addresses
must be reserved in the gateway and never dialed on the host network. The proxy
requires the expected TLS name and HTTP authority for each address. The host
opens no additional listener.

Upstream requests use fixed GitHub authorities, IPv4 addresses checked against
the gateway egress policy at dial time, and normal public TLS verification.
Resolve the upstream names independently of guest DNS. Try Quad9 first and
Cloudflare if the first lookup yields no reachable allowed IPv4 address. Bound
both attempts and check the resolver and each connection destination against
egress policy. Bind credentials to the exact upstream authority. The upstream
client avoids ambient proxies and automatic redirects. Reject ambiguous request
targets, encodings, and headers before building a fresh upstream request.

Box generates a per-host homebox CA. Its key lives in the owner-only box state
with mode `0600`. Box signs short-lived leaves for the two GitHub names and
passes only the leaves and their keys to the opted-in gateway. The guest
receives only the public CA certificate, installed in the guest trust store
over pinned SSH. Base image builds and exports must never receive any key.
The CA private key remains outside the gateway's file allowlist.

Prefer the existing host `gh auth token --hostname github.com` login. The
unconfined box launcher obtains the token at start and delivers it over an
inherited private descriptor to the opted-in gateway. Keep it out of arguments,
the gateway environment, logs, state files, and the guest. Missing or expired
credentials fail closed. Stop and start the opted-in VM through box to recover
from a gateway exit or adopt a rotated host credential. Box creates a fresh
gateway attachment and delivers the credential at launch. See the
[gateway socket recovery decision](decisions.md#gateway-socket-recovery).
A token file would require an extra long-lived copy and a separate rotation
procedure.

The [dedicated macOS account pilot](spikes/macos-vm-user.md#ownership-and-control-path)
uses a signed-out gateway. Any future credential handoff across host accounts
needs a reviewed path that keeps the owner's login files and CA signing key
outside the worker account.

## Guest opt-in

Proposed host commands are `box new NAME --github` and
`box github on|off NAME`. Store the opt-in in the host VM record. Start with
the Ubuntu guest profile on both supported host OSes. For existing VMs,
record changes while the VM is stopped and reconcile over pinned SSH on the
next isolated start.
Disable host credential delivery and close existing authenticated connections
when opting out. Remove the managed trust and placeholder configuration from
the guest. Restores and clones need their own host opt-in.

Use a fixed public placeholder in the guest's GitHub CLI environment and Git
HTTPS credential helper. Clients use the usual GitHub URLs. Curl and agents that
use the OS trust store can use the same paths and placeholder. Clients with
an independent trust store need the public CA configured in that store. Git via
SSH and clients using external identity flows operate with their own credentials.
The proxied GitHub web hostname serves Smart HTTP Git and the read-only
download routes below. In strict mode, ordinary web pages are anonymous.
The proxy refuses redirects to asset upload hosts.

## Request policy

At startup the proxy selects and logs a mode using
[GitHub's token prefixes](https://docs.github.com/en/organizations/managing-programmatic-access-to-your-organization/github-credential-types).

- **Trust** applies to fine-grained personal access tokens (`github_pat_`).
  The proxy authenticates requests to `github.com` and `api.github.com`.
  GitHub enforces the token's permissions, including for REST, GraphQL,
  force-pushes, branch deletion and workflow operations. The proxy skips
  local push verification, and `--allow-workflows` has no effect.
- **Strict** applies to all other credentials. The proxy supplies the
  credential only for allowlisted operations. Unlisted operations go to
  GitHub anonymously. Explicitly denied operations get a refusal, and
  receive-pack pushes still require verification.

Both modes build fresh upstream requests with a limited set of headers.
Guest authorization and cookies are stripped, and the proxy omits upstream
`Set-Cookie`. Anonymous requests also strip recognized token query parameters.
Request bodies are capped at 2 MiB, with a 64 MiB cap for receive-pack.
The authority, TLS and egress checks apply to all upstream requests.

### Strict mode

Authorize parsed, canonical requests. Check complete bounded write bodies,
reject unsupported protocol extensions and forward the validated bytes or
canonical representation for authenticated operations.

- **Git HTTPS.** Allow discovery and upload-pack reads. Parse all receive-pack
  ref commands, reject malformed or duplicate commands, and limit writes to
  branch refs. Allow creation with a zero old object ID. Refuse deletion
  with a zero new object ID. For an existing branch, prove that the old commit
  is an ancestor of the new commit. Preserve the validated old and new IDs in
  the forwarded request so a concurrent ref change fails the server's
  expected-old-value check. Forward Git's flush-only `0000` probe, which it sends
  before a chunked push larger than `http.postBuffer`. It carries no ref
  commands, and the push that follows gets the full checks.
- **REST.** Enumerate method and path pairs. Allow reviewed read endpoints
  and operations for repo creation, issue and PR work, comments, releases
  and permitted workflow runs.
  Deny repo and branch deletion, forced ref updates, and mutations to
  rulesets, branch protection, collaborators, deploy keys, hooks, secrets and
  repository protection settings. Treat credential minting and revocation as
  outside the allowlist. Review authenticated download and log endpoints for
  credential-bearing data before enabling them.
- **GraphQL.** Parse the document and require exactly one operation. Check
  mutation field names independently of aliases, and refuse top-level
  mutation fragments. Authenticate reviewed mutation fields. Refuse
  explicitly denied mutations and forward other unlisted mutations
  anonymously. A mutation document runs entirely with one credential policy.

### Downloads and redirects in both modes

Support GET for API release asset IDs, ZIP and tarball archive
endpoints, and their canonical `github.com` download paths. For a
`/releases/download/TAG/FILE` or `/releases/latest/download/FILE` URL, look
up the tagged or latest release with the GitHub API, match the exact asset
name, and request its numeric ID as binary data.
GitHub's private web release download expects a browser session. For a
binary release asset or archive, follow at most one HTTPS 302 to the
[allowlisted GitHub delivery path](../internal/githubproxy/download.go).
Archive redirects must match the requested repository and format. Fetch
the bytes with a new request without the host token, guest headers or
cookies. Stream the file back through the original response, keeping the
signed URL, redirect headers and delivery errors on the host. If the
upstream stream fails after headers have been sent, abort the response so
the client can detect an incomplete file.
Other upstream redirects are refused. Delivery requests never carry the
GitHub token.

### Audit log

Log policy decisions to the host's per-VM daemon log. Record the GitHub
authority, operation, and HTTP status using structured fields. A refused push
also records a fixed `reason` such as `branch-deletion`, `pack-limits`,
`worker-channel`, or `worker-unavailable`. Worker lifecycle entries record the
exit status or signal separately. Refused and anonymously forwarded requests
include the HTTP method and a path capped at 256 bytes. The log redacts the
host token, placeholder and recognized GitHub token strings. Rate-limit
request logs and omit headers, bodies, query strings and Git objects.

## Push verification decision

This verification applies in strict mode. GitHub's [compare API](https://docs.github.com/en/rest/commits/commits#compare-two-commits)
can prove ancestry for commits already present in the repository network.
Ordinary pushes often introduce the proposed tip for the first time in the
incoming [receive-pack packfile](https://git-scm.com/docs/gitprotocol-pack).
A compare-only check must refuse such a push. Allowing a missing comparison
would fail open on an unproved update.

The owner approved a separately confined verifier on 2026-11-28, following
the lead's proposal. Use Git plumbing on a temporary bare cache for the repository, populated
through the proxy's confined egress. Include advertised branch and tag tips so
a thin pack can refer to objects from a non-default branch. Repositories with
more than 256 distinct advertised tips or packs beyond the configured limits
fail closed. Quarantine incoming objects, use
`git index-pack --fix-thin --strict`, and prove each existing branch update
with `git merge-base --is-ancestor`. Use Seatbelt on macOS and Landlock and
seccomp on Linux. The verifier has no network or credentials and writes only
to its cache and quarantine. Bound the pack size, object count, inflated bytes
and runtime. Linux applies a hard 2 GiB `RLIMIT_AS` per process, inherited by
Git. The worker starts with `GOMAXPROCS=2` and `MALLOC_ARENA_MAX=2`. The Go
runtime reserves address space for heap metadata and thread stacks. Scheduling
parallelism can increase thread demand, and glibc normally scales its arena
limit with host CPU count. Capping both leaves room for thread stacks and pack
processing under the same hard limit. macOS uses Git allocation limits and
a Git child footprint watchdog.

The separate supervisor passes the worker's socket to the gateway over a
private inherited socket. The supervisor receives fixed worker requests and
holds no proxy credentials or Git payloads. It starts at most one worker per
second. An interrupted exchange fails closed and discards the worker. The
next push gets a fresh verifier without restarting the VM. An exit between
pushes is detected when the gateway next asks for a worker.

Reject a push containing any ref deletion before verification. Forward the
original request only after every update passes. Git's `--force` flag is
client-side. The policy refuses non-fast-forward updates.

By default, the verifier also refuses pushes that add or modify files under
`.github/workflows/`. Compare against the old tip for an existing branch
and against the merge base with the default branch for a new branch. Refuse
workflow dispatch, rerun and repository dispatch API calls by default.
In strict mode, a per-VM `--allow-workflows` option permits these operations. Actions can run
with repository secrets and permissions outside the proxy.

## Threat model

A guest with root can read its own trust configuration and placeholder, and
can issue arbitrary requests to the proxy using that placeholder. It cannot
use the placeholder as a GitHub credential. In trust mode the guest can
exercise the fine-grained token's permissions on its selected repositories,
subject to GitHub's rules. Choose the smallest set of repositories and
permissions needed. To prevent force-pushes and branch deletion in trust
mode, configure GitHub rulesets that apply to the token's identity. The guest
keeps public internet access and can use independent credentials that it
already holds.

A permitted operation can have downstream effects. A pushed workflow or a
workflow dispatch may execute with repository secrets or an identity that can
modify other repositories. PR merges can also run workflows or trigger
GitHub's automatic head-branch deletion. The proxy enforces its policy on direct requests. Existing GitHub automation
remains outside its control, including on VMs with the default workflow
restrictions.

A compromise of the opt-in gateway can expose the credential it holds. The
Lima hostagent, the SSH relay's guest-facing side and other VMs receive no
credential store access. Keep the authority pins, egress checks, bounded
request parser and process confinement in the security review.

## Verification

Exercise each allow and refusal with policy unit tests and a fake GitHub
integration test. Verify a normal fresh-commit push, multi-ref push,
non-fast-forward refusal, branch deletion refusal and repo deletion refusal,
including a check that rejected requests never reach the upstream server.

In a disposable VM, exercise `gh auth status`, `gh repo view`,
`git ls-remote`, clone, push to main, create and push a branch, and open a PR
against a private test repository. Verify the same refusals and anonymous public reads in strict mode. In
trust mode, confirm GitHub accepts regular pushes and permitted force-pushes
and branch deletions on disposable branches. Verify GitHub rulesets reject
those operations on a protected branch and the token cannot write to a
repository outside its scope. Compare private release downloads via `gh release download` and
`/releases/download/TAG/FILE` against the uploaded fixture. Check ZIP and
tar.gz archives from the web routes and REST archive endpoints.
For leak testing, use the [smoke scanner](../smoke/github/README.md) to search
guest environment, files and readable process memory for a SHA-256
fingerprint. The scanner never receives the real host token. Inspect credential-delivery arguments,
logs and image inputs on the host. Record the scope of the guest scan and
the boundaries observed in the live run. Run the change and full test tiers.

## Experimental agent proxies

Claude Code and Codex have independent Ubuntu VM opt-ins. Use
`box new NAME --claude` or `box new NAME --codex`, or use
`box claude on NAME` and `box codex on NAME` while the VM is stopped.
The guest commands `box-claude` and `box-codex` use separate client state
under `~/.local/state/homebox-claude` and `~/.local/state/homebox-codex`.
Native sign-in remains the default. The guest wrappers use public
placeholders and a public CA scoped to those clients.

Both clients passed the [owner-only billing pilot](spikes/agent-proxy-billing.md#owner-only-gateway-pilot).
Claude Code completed six requests with no change in the owner's paid
credit balance. Codex completed 14 follow-up prompts before the weekly
meter rose, with no change in credits. Other sessions share the meters.
The proxy does not cap spend or disable paid overflow.

On the host, use an owner-only `~/.homebox/agent-credentials/` directory
with mode `0700`. Set up the host sign-ins before opting in:

- Claude Code uses a dedicated `claude setup-token` credential at
  `claude-oauth-token`, a regular file with mode `0600`. Box reads it
  into memory and passes it to the gateway on a private inherited descriptor.
  The one-year setup token has no refresh grant. Rotate it on the host and
  restart opted-in VMs when it expires.
- Codex uses the dedicated `codex/` directory with mode `0700`. Sign in
  with `CODEX_HOME=~/.homebox/agent-credentials/codex`, file credential
  storage and `forced_login_method = "chatgpt"`. `auth.json` must have
  mode `0600`. Stop Codex-enabled VMs before signing into that directory
  again. A confined host broker locks across homebox refreshes, sends the
  refresh to the exact OpenAI OAuth authority and atomically replaces
  `auth.json`. The gateway receives the access token and account ID over
  its inherited socket. Only the broker accesses the sign-in directory.

The TCP 443 listeners exist inside the gateway's network stack at reserved
documentation addresses. The guest commands use the gateway's TLS names.
The proxy checks both SNI and HTTP authority. Its upstream client uses host
egress policy, the [same DNS fallback as GitHub](#routing-and-trust)
and verified public TLS for fixed providers. Claude allows only
`POST /v1/messages` and `POST /v1/messages/count_tokens`. Codex allows
model discovery and HTTP Responses inference. OAuth routes, redirects and
WebSocket upgrades are refused. Only reviewed headers and numeric usage
fields return to the guest. The model stream carries the provider's normal
output. An upstream read failure aborts the guest response so clients can
detect an incomplete stream. API keys are outside the proxy.

Guest root can use the placeholder to make allowed requests against the
opted-in account. Those requests can consume its usage allowance. Paid
overflow settings belong to the provider account. Confirm quota and paid
overflow before a live billing test.

Use the matching `off` command while stopped to disable the listener and
remove managed guest launchers and trust on the next boot. Saved images
still carry the guest disk. A clone reconciles inherited proxy settings
against its own host opt-in before use.
