# Agent proxy billing spike

The December 2026 Mac probe verified how the installed clients send synthetic
credentials. **Neither client has passed the live subscription billing test.**
There was no provider traffic, account login, API key, or subscription spend.
The [billing decision](../decisions.md#agent-billing) still applies.

## Claude Code

**Verdict: hold.** Anthropic documents passing an existing Claude OAuth login
through an LLM gateway. Its legal guidance also prohibits third-party
developers from collecting, storing, or intermediating Claude credentials and
from routing consumer-plan requests on behalf of their users. The documented
pass-through keeps the real login in the client. Ask Anthropic whether a
single-owner homebox installation may hold that login on the host and
substitute it for a guest placeholder. Keep native per-VM sign-in until the
scope is confirmed and a live billing test passes.
[Gateway billing](https://code.claude.com/docs/en/llm-gateway#subscriptions-and-gateways)
· [Authentication policy](https://code.claude.com/docs/en/legal-and-compliance#authentication-and-credential-use)

- **Model requests.** The native model host is `api.anthropic.com`. Claude Code
  sends a Claude login in `Authorization: Bearer …` and includes an OAuth
  capability in `anthropic-beta`. Preserve both that capability and
  `anthropic-version` if Anthropic confirms support for host substitution.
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
- **Live billing evidence.** If Anthropic confirms the design, compare the
  direct and proxied runs in Claude Settings → Usage and Claude Code
  `/usage`. Record the plan window percentages before and after the paired
  runs and confirm no usage credits were consumed. Record sanitized unified
  rate-limit response fields if present and correlate them with the plan
  windows. No stable public contract for those response fields was established
  here. Local status shows the selected login. The test fixture proves that
  the client can select OAuth even with a fake credential.
  [Claude Code commands](https://support.claude.com/en/articles/14553413-claude-code-cheatsheet)
  · [Plan windows](https://support.claude.com/en/articles/9797557-usage-limit-best-practices)
  · [Paid usage credits](https://support.claude.com/en/articles/12429409-manage-usage-credits-for-paid-claude-plans)

## Codex

**Verdict: conditional.** Test Codex first. Start with the CLI's documented
custom Responses provider using ChatGPT auth and an explicit host gateway
URL. The loopback probe verified this client path over HTTP. It still needs a
live billing run, TLS transport verification and a guest credential leak
check. OpenAI documents a separate Sign in with ChatGPT preview for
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

1. Verify the test account has included quota and paid overflow is disabled
   or unavailable. Use a dedicated disposable sign-in and an owner-only host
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
4. Clean up the dedicated state and revoke the test credential with the
   provider. Do not sign out existing sessions to clean up a test session.

## Owner-only gateway pilot

The 2026-12-19 Mac pilot used the owner's dedicated subscription sign-ins.
Codex 0.172.0 answered the same small prompt directly and from a disposable
Ubuntu guest through the gateway. It used GPT-6.2 Sol. The included weekly
meter was rounded and did not move during the successful request. The credit
balance was zero before and after. The usage response did not establish
whether automatic reload was enabled. Billing attribution remains
inconclusive. The confined broker rotated both Codex tokens and atomically
persisted the renewed sign-in. Guest model discovery worked after renewal.

The Claude Code setup token could not read the account usage endpoint
(HTTP 403). Paid overflow and included allowance could not be checked from
that sign-in, so the pilot stopped before sending a Claude model request.
The guest gateway refused the OAuth route for both clients. Continue native
per-VM sign-in pending the remaining billing checks.

## Reproduce the local check

Use the installed macOS CLIs and the [loopback probe](../../spikes/agent-proxy/probe.js).
Pass an existing private evidence directory to `node spikes/agent-proxy/probe.js
EVIDENCE_DIRECTORY`. The probe creates disposable CLI state, allows the
clients to reach only its loopback listener and prints request paths and
authentication booleans. The fixture deliberately returns errors. It has no
upstream or TLS trust changes and cannot establish live billing or renewal.
