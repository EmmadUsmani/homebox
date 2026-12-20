# Agent proxy billing spike

Both clients passed their [owner-only billing checks](#owner-only-gateway-pilot)
on 2026-12-19. The Mac pilot used real subscription sign-ins through the
gateway. The separate loopback probe used only synthetic credentials and
made no provider requests. The [subscription-only rule](../decisions.md#agent-billing)
applies to both clients.

## Claude Code

**Owner-observed billing check passed.** Anthropic documents passing
an existing Claude OAuth login through an LLM gateway. Its legal guidance also prohibits third-party
developers from collecting, storing, or intermediating Claude credentials and
from routing consumer-plan requests on behalf of their users. The documented
pass-through keeps the real login in the client. The
[owner accepted the terms risk](../decisions.md#claude-code-and-codex-credential-proxies)
for this personal setup. The billing check establishes no vendor approval.
[Gateway billing](https://code.claude.com/docs/en/llm-gateway#subscriptions-and-gateways)
· [Authentication policy](https://code.claude.com/docs/en/legal-and-compliance#authentication-and-credential-use)

- **Model requests.** The native model host is `api.anthropic.com`. Claude Code
  sends a Claude login in `Authorization: Bearer …` and includes an OAuth
  capability in `anthropic-beta`. The gateway forwards that header and
  `anthropic-version` when it supplies the host login.
  Claude Code 2.1.332, with a fake `CLAUDE_CODE_OAUTH_TOKEN` and a loopback
  `ANTHROPIC_BASE_URL`, sent the placeholder on `POST /v1/messages` with the
  OAuth capability and without an `x-api-key` header.
  [Network requirements](https://code.claude.com/docs/en/network-config#network-access-requirements)
  · [Gateway request headers](https://code.claude.com/docs/en/llm-gateway-protocol#request-headers)
- **Login and renewal.** Browser sign-in uses `claude.com` and `claude.ai`.
  The client exchanges and refreshes the browser login via
  `platform.claude.com`. Keep that OAuth traffic outside a guest model proxy.
  `claude setup-token` generates a one-year subscription token, supplied to
  the CLI as a single environment variable with no refresh token. Plan for
  owner rotation. Remote Control, Claude connectors and `--bare` have
  different authentication requirements and are outside this probe.
  An API key or gateway credential can take precedence over a subscription
  login. Gateway credentials select per-token billing under the gateway's
  upstream account. A base URL alone preserves the client's Claude login.
  [Authentication and precedence](https://code.claude.com/docs/en/authentication)
  · [Gateway billing](https://code.claude.com/docs/en/llm-gateway#subscriptions-and-gateways)
- **Live billing evidence.** Compare Claude Settings → Usage before and
  after the gateway run. Use Claude Code `/usage` where available. Record
  plan percentages and whether usage credits changed. Correlate sanitized
  rate-limit response fields, when present, with the plan
  windows. No stable public contract for those response fields was established
  here. Local status shows the selected login. The test fixture proves that
  the client can select OAuth even with a fake credential.
  [Claude Code commands](https://support.claude.com/en/articles/14553413-claude-code-cheatsheet)
  · [Plan windows](https://support.claude.com/en/articles/9797557-usage-limit-best-practices)
  · [Paid usage credits](https://support.claude.com/en/articles/12429409-manage-usage-credits-for-paid-claude-plans)

## Codex

**Weekly plan check passed.** The installed CLI used a custom HTTP
Responses provider with ChatGPT authentication through the TLS gateway.
OpenAI documents a separate Sign in with ChatGPT preview for
open-source applications if a distributed homebox integration needs its own
OAuth client. Confirm eligibility and registration before adopting that
route. OpenAI's consumer terms prohibit credential sharing and circumventing
service restrictions or usage limits. Keep any live test owner-only, respect
the account's limits and use only the owner's authorized session.
[Custom provider authentication](https://learn.chatgpt.com/docs/auth#alternative-model-providers)
· [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source)
· [Terms of Use](https://openai.com/policies/terms-of-use/)

- **Model and account traffic.** The default native ChatGPT model base is
  `https://chatgpt.com/backend-api/codex`. ChatGPT account and usage traffic
  also uses the ChatGPT backend, with a distinct path for usage. Codex CLI
  0.172.0, pointed at a loopback Responses provider with
  `requires_openai_auth = true`, sent the access placeholder in
  `Authorization: Bearer …` and the fixture workspace in `chatgpt-account-id`
  on model discovery and the HTTP Responses request. The stock provider
  also supports WebSocket streaming. This probe exercised HTTP only.
  [Provider defaults](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/model-provider-info/src/lib.rs)
  · [ChatGPT backend client](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/backend-client/src/client.rs)
- **Local credentials.** `codex login --device-auth` signs in through
  OpenAI's browser flow. File-based managed sign-in persists an ID token,
  access token and refresh token in `auth.json`. Keep API-key and provider
  credential overrides absent and set `forced_login_method = "chatgpt"` for
  the managed-login test. The installed CLI rejected an opaque ID
  placeholder. With a structured synthetic ID fixture and an opaque access
  placeholder, `codex login status` reported ChatGPT and inference sent the
  placeholder to the fixture endpoint. This status and ID-token plan claims
  establish client state only.
  [Login methods](https://learn.chatgpt.com/docs/auth)
  · [Token representation](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/login/src/token_data.rs)
- **Renewal.** Managed sign-in lets Codex refresh and persist its own tokens.
  The native refresh endpoint defaults to `https://auth.openai.com/oauth/token`
  and may depend on the issuer stored at sign-in. A stale fixture or a
  rejected authenticated request can trigger managed auth recovery. Keep the
  real refresh session and rotation host-side. Avoid sending real OAuth
  refresh responses to the guest. Expiry and 401 recovery are separate pilot
  checks. The app-server's externally managed token mode asks its caller for
  new tokens on a 401 and would expose a real access token if run with one
  inside the guest.
  [Managed refresh source](https://github.com/openai/codex/blob/rust-v0.172.0/codex-rs/login/src/auth/manager.rs)
  · [App-server authentication](https://learn.chatgpt.com/docs/app-server#authentication)
- **Live billing evidence.** Use the provider's usage dashboard and
  app-server `account/rateLimits/read` before and after a direct run and the
  gateway run. Record observed window durations, utilization and any credit
  use. Use upstream rate-limit fields on successful Responses requests for
  corroboration if available. Which windows are present depends on the plan.
  Paid ChatGPT credits can fund additional Codex activity even with OAuth, so
  check included allowance and credit usage separately.
  [App-server rate limits](https://learn.chatgpt.com/docs/app-server#6-rate-limits-chatgpt)
  · [ChatGPT plan limits and credit usage](https://help.openai.com/en/articles/12642688-chatgpt-rate-card-for-plus-pro-and-business)

## Live acceptance check

1. Verify included quota and check paid overflow before sending a prompt.
   Prefer disabled overflow. If the owner approves a metered check with
   overflow available, stop on credit changes or limit warnings. Use a dedicated disposable sign-in and an owner-only host
   store. Keep API credentials absent and fail closed on missing OAuth,
   wrong authority or disallowed routes. Use the same model and small prompt
   for the direct and gateway runs.
2. Record the provider's plan window, credits and request outcome for each
   run. Capture only the allowed billing fields, never raw headers, token
   claims or response bodies. Other active clients on the same plan and
   rounded counters can obscure the delta. Mark usage inconclusive when
   attribution is ambiguous and repeat during a quiet window.
3. Repeat after access renewal on the host. In a disposable Ubuntu VM, check
   that the allowed model calls work and the guest sees only a placeholder,
   including in its files and process environment. Route only reviewed model
   and usage operations. Keep TLS verification enabled and keep real OAuth
   exchanges, browser sessions and token responses on the host. Follow the
   [credential proxy verification](../credential-proxy.md#verification) for
   leak checks and refusal tests.
4. Remove the disposable VM and scratch state. Leave owner-managed sign-ins
   in place. Revoke disposable credentials only with the owner’s approval.

## Owner-only gateway pilot

On 2026-12-19 a disposable Ubuntu VM on a Mac used dedicated host
subscription sign-ins. The owner authorized the following checks with
included quota available. Claude had paid overflow enabled and Codex did
not report its automatic reload setting. The pilot therefore tracked
credits explicitly. Neither check guarantees that future requests stay
within a plan's allowance.

**Claude Code passed the owner-observed check.** The setup token received
HTTP 403 from the usage endpoint. The owner compared Claude Settings →
Usage before and after six proxied prompts instead. All six returned HTTP
200 and the CLI exited successfully each time. A local JavaScript answer
check did not match, so that answer's correctness is unknown. There were
no retries or limit warnings. The balance and spent field stayed unchanged
with usage credits enabled. Session usage rose by one percentage point
and weekly usage stayed flat. Other sessions also used the account, so
the unchanged credit balance was the deciding observation.

**Codex passed the weekly plan check.** Codex 0.172.0 answered a small
prompt directly and through the gateway. The initial rounded meter did
not move. The confined broker rotated the access and refresh tokens,
persisted the updated sign-in and served guest model discovery after
renewal. A follow-up batch used GPT-6.2 Sol for all 14 proxied prompts.
The host checked `account/rateLimits/read` before the batch and after each
reply. The 10,080-minute meter first rose by one percentage point after
prompt 14, ending the run. The balance remained zero and the credit flags
did not change. The account-wide meter supports subscription usage but
cannot isolate this batch from other clients.

Both clients required the scoped CA. The gateway refused OAuth routes,
missing placeholders and incorrect authorities. Bounded unprivileged
scans found no host credential matches in sampled guest files, process
environments or readable client memory. The VM and scratch state were
removed. The owner retained both dedicated sign-ins.

## Reproduce the local check

Use the installed macOS CLIs and the [loopback probe](../../spikes/agent-proxy/probe.js).
Pass an existing private evidence directory to `node spikes/agent-proxy/probe.js
EVIDENCE_DIRECTORY`. The probe creates disposable CLI state, allows the
clients to reach only its loopback listener and prints request paths and
authentication booleans. The fixture deliberately returns errors. It has no
upstream or TLS trust changes and cannot establish live billing or renewal.
