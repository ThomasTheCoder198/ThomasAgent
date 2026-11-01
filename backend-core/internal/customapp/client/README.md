# Custom App client

## Purpose
Performs one Custom App tool call for the run loop: sign an App token, `POST` the validated input to the App, apply the retry rules, and split the answer into what the model reads and what the UI shows. It does not choose tools, check policy or approvals, validate the input against the tool schema, or write the audit row (`chat/service`, 3a.3).

## Entry points
- `AppClient.Call(ctx, AppCall) (AppResult, error)` — built by `NewAppClient(cfg, http, signer, log, toolLog, opts...)` in `cmd/core/container.go` (`ClientContainer.CustomApp`). `WithClock` replaces the clock, the jitter and the backoff wait in tests.
- `IdempotencyKey(originRunID, toolCallID)` — the key of every attempt of one call: hex sha256 of `<run id>:<tool call id>`. An approved call passes the **parked** run's id, so the key survives the park.
- `GuardConfig(cfg)` — the SSRF policy mapping (`APP_DESTINATION_REJECTED` / `APP_UNAVAILABLE` / `DEPENDENCY_TIMEOUT`). `cmd/core.newAppHTTPClient` builds the transport as `outbound.Instrument(guarded.Transport, outbound.TargetApp, metrics, true)` with the guard's `CheckRedirect` and no client timeout.
- Files: `app_client.go` (call, logging), `retry.go` (attempt loop and classification), `response.go` (response rules).

## Dependencies
- Uses: `platform/apptoken` (a fresh token per attempt: `aud` = the App's id, `scp` = `tool:<name>`, `ch`, `aid`, `vid` only for the widget, never `kb`), `platform/outbound`, `platform/retry` (`Backoff` only), `platform/calllog`, `platform/tenant`, `platform/requestid`, `config.CustomAppConfig`.
- Used by: `cmd/core` (wiring) and the chat run loop (`chat/service` `AppCaller`, 3a.3-2), which validates the input against the tool schema, audits the call and applies `failureMode` around it.

## Run & test
```bash
go test ./internal/customapp/client -count=1 -race
```

## The call
1. The org comes from the context tenant (`call.OrgID` must equal it or be empty); a missing tenant returns `ErrMissingTenant` and sends nothing. A missing request id, an invalid `Idempotency-Key` or an org mismatch is a core bug: `INTERNAL_ERROR`, nothing sent.
2. The deadline is `min(tool timeoutMs, CORE_CUSTOM_APP_MAX_TIMEOUT)` for the whole call, retries included. The URL is `baseUrl` (trailing `/` trimmed) + the tool's `route`.
3. Headers: `Authorization: Bearer`, `Content-Type` and `Accept: application/json`, `X-Request-Id`, `Idempotency-Key`, `User-Agent: thomas-core`. No cookies. Redirects are refused.
4. `GetBody` is cleared on purpose: net/http cannot rewind the POST, so it never resends it on a dropped keep-alive connection, and `AppClient` is the only retry layer.

## Retry rules (R12)
Safety depends on whether the request was **written** (an `httptrace` `WroteRequest` hook), not on the kind of error. The same `Idempotency-Key` goes on every attempt; a fresh token is signed for each.

| Outcome | Any tool | Only `idempotent: true` tools | Never |
|---|---|---|---|
| Dial refused, DNS or TLS failure (nothing written) | retry | | |
| Reset, EOF before headers, header timeout (written) | | retry | |
| 429, 503 | retry | | |
| Other 5xx | | retry | |
| Context deadline | | | `DEPENDENCY_TIMEOUT` at once (no time is left) |
| SSRF rejection, redirect (3xx with `Location`) | | | `APP_DESTINATION_REJECTED` |
| Other 4xx | | | `APP_TOOL_FAILED` |
| Invalid 2xx answer, other 1xx/3xx | | | `APP_RESPONSE_INVALID` |

Up to `CORE_CUSTOM_APP_TOOL_MAX_ATTEMPTS` attempts, with full-jitter backoff (`RETRY_BASE_DELAY`, `RETRY_MAX_DELAY`) and a `Retry-After` (seconds or HTTP date) as a floor. If the wait is not shorter than the time left, the call fails at once with `APP_UNAVAILABLE` (`details.reason = retry_after_exceeds_deadline`) without sleeping. Delta-seconds exceeding the duration range saturate to the largest duration, so an oversized valid delay still fails immediately.

## Response rules (R18)
- 2xx with `Content-Type: application/json` (media type only) and a JSON **object** of at most `CORE_CUSTOM_APP_MAX_RESPONSE_BYTES`; at most cap+1 bytes are read. Otherwise `APP_RESPONSE_INVALID` with `details.reason` = `content_type`, `not_json`, `not_object`, `too_large` or `status`. Never retried.
- `ModelOutput` is `_thomas.modelOutput` when it is a string or an object, else the object without `_thomas` (a malformed hint is ignored). `UIOutput` is the object without `_thomas`. The size cap on what the model sees (`ToolOutputMaxChars`) and the `<tool_output>` wrapper belong to the run loop.
- A 4xx becomes `APP_TOOL_FAILED` with `details.appCode`, `details.appMessage` and `details.status`. The body is read through `CORE_CUSTOM_APP_MAX_ERROR_BODY_BYTES`; a missing or malformed code is `UNKNOWN`; code and message are stripped of control characters and cut to 64 and 500 runes. Deadline expiry or cancellation while reading that body returns the call's timeout or cancellation error without retrying.
- No error carries the URL, a header, the token or a body: net/http's `*url.Error` is never wrapped.

## Observability (R21)
One `app call` line per call, written at the end: `method`, `status` (last HTTP status, 0 if none), `duration_ms`, `attempt` (number of attempts), `jti` (the last token's), `outcome`, `error_code`; `request_id` comes from the shared logger. Never the token, the URL path or any body. Then one `tool.call` line through `ToolLogger` (`App` = slug, `Tool` = name, `ErrorCode`, `Duration`); `cmd/core` marks it `CustomApp`, so `tool_calls_total` uses the bounded labels `custom`/`custom`. `outbound_*{target="app"}` comes from `outbound.Instrument`.

## Common failures
- `APP_DESTINATION_REJECTED` for a dev App → its `host:port` is not in `CORE_CUSTOM_APP_PRIVATE_ALLOWLIST`, or the host resolves to a private address.
- A slow tool fails at the connect timeout → it should not: the guard's `Timeout` is `MaxTimeout` and only the dial uses `CORE_CUSTOM_APP_CONNECT_TIMEOUT`; check `GuardConfig`.
- A side-effecting tool answered 5xx or dropped the connection and was not retried → by design (R12): it is not `idempotent`. Declare `idempotent: true` only if the App deduplicates on the `Idempotency-Key`.
