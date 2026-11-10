# Outbound HTTP

## Purpose

Creates the provider and Custom App HTTP clients with destination validation and DNS pinning. Callers own response byte limits and outbound logging boundaries.

## Entry points

- `NewGuardedClient(GuardConfig)` returns a guarded `*http.Client`. `GuardConfig{Timeout, PrivateAllowlist, Rejected, Unavailable, TimedOut}` carries the transport timeout, the exact `host:port` private allowlist and the per-target catalog mapping; all three codes are required.
- `NewGuardedClientWith(cfg, Resolver, Dialer)` is the same with a caller-chosen resolver and dialer: tests run the guard without DNS or sockets, and `cmd/core` gives App calls a dialer with `CORE_CUSTOM_APP_CONNECT_TIMEOUT` while `cfg.Timeout` (TLS, response headers, idle) is the longest tool timeout.
- `NewClient(timeout, privateAllowlist)` is the LLM provider client: `NewGuardedClient` with `LLM_PROVIDER_REJECTED` / `PROVIDER_UNAVAILABLE` / `DEPENDENCY_TIMEOUT`. App calls (`internal/customapp/client`) use `APP_DESTINATION_REJECTED` / `APP_UNAVAILABLE` / `DEPENDENCY_TIMEOUT` and the metric label `TargetApp`.
- `Instrument(next, target, recorder, propagateRequestID)` wraps a transport to record `outbound_*` metrics; the ragx (`TargetRagx`) and Custom App (`TargetApp`, R11) transports enable request-id propagation; `TargetMCP` (org-registered MCP servers, third parties) and `TargetComposio` (Composio REST, M3b) never do, like `TargetLLM`. `internal/platform/ragx` builds core's ragx client with it (not with `NewClient`: deadlines come from the caller's context).

`Instrument` clones requests, removes every case spelling of supplied `X-Request-Id` headers, and adds a validated context ID only when propagation is enabled for the `ragx` or `app` target (model providers always lose it). HTTP 4xx/5xx responses and transport failures are recorded as errors.
- `IsRagxTraceID(id)` is the one check for the OpenTelemetry 32-hex trace id read from the `X-Ragx-Trace-Id` response header; `calllog` and `ragx` log it only when it passes.
- `IsSupportedScheme` shares the named HTTP/HTTPS scheme policy with LLM provider service validation.
- `ValidateStaticURL(raw, privateAllowlist)` checks a URL as written (an App manifest's `service.baseUrl`) with no DNS call and returns `VALIDATION_FAILED`: HTTPS (or an allowlisted `host:port`), no userinfo, query or fragment, no IP literal the policy refuses, no hostname whose last label is all digits. DNS is checked only at call time, where the dialer pins the address.
- `ValidatePrivateAllowlist` validates exact `hostname:port` configuration without reading environment variables.

## Dependencies

- Uses Go HTTP, DNS and IP libraries and the shared error catalog.
- Used by core startup, provider catalog calls and config validation.
- Resolver/dialer ports belong to this consumer and support deterministic unit tests.

## Run & test

```bash
cd backend-core
go test ./internal/platform/outbound ./internal/platform/config -count=1
```

## Conventions

Public destinations require HTTPS. Requests with credentials, fragments or unsupported schemes are rejected before transport. Every DNS answer must be permitted before any dial; connections use checked IP literals while HTTP keeps the hostname for TLS verification. Hostnames whose last label is all digits (`2130706433`, `0177.0.0.1`) are rejected at validation and at dial time: some resolvers read them as IPv4. Real IP literals are unaffected. Reserved and special-use ranges, IPv4-mapped IPv6, unspecified addresses and multicast are rejected. Exact private allowlist entries permit HTTP plus private/loopback addresses; `169.254.0.0/16` and `fe80::/10` (cloud metadata, link-local) are a `neverAllowed` list checked before the allowlist exception, so no allowlist entry can reach them.

Per-target mapping: every policy error, the redirect refusal and the safe network/body errors go through the `GuardConfig` codes (`Rejected` for refused destinations and redirects, `Unavailable` for other DNS/dial/TLS/body failures, `TimedOut` for context deadlines and network timeouts during connection/headers). Cancellation maps to `Unavailable` with the safe context cause; body read/close failures map to `Unavailable`. Socket and DNS timeout errors need not wrap `context.DeadlineExceeded`. `ValidateStaticURL` (App manifests) uses the App codes as its cause. The response body cap is not applied here: `AppClient` wraps the body with `io.LimitReader`. Tests inject a resolver and dialer through `newGuardedClientWith` (this package) or the public `NewGuardedClientWith` (other packages; `NewGuardedClientForTest` is the same function for this package's external tests).

Redirects are rejected and ambient HTTP proxies are disabled. No package state is mutable globally. Dial/DNS/TLS/body errors discard raw causes; policy rejections use the target's nonretryable code and network failures use retryable catalog errors. This layer does not log: the caller logs once, with the request id.

Go `http.Client.Do` adds the request URL to its `url.Error` even when the transport cause is safe. Catalog callers must map errors to safe catalog codes without retaining that raw wrapper, and must never log request URLs, headers or bodies.

This module has no tables. It connects providers owned by the [Platform tenant](../../../../docs/glossary.md); M1 business `tenant_id` comes from trusted context. Private exceptions grant network access only, never tenant access.

## Common failures

- Rejected destination: use public HTTPS or explicitly configure the exact private hostname and port.
- Mixed public/private DNS answers: fix provider DNS; any denied answer rejects the destination.
- Invalid allowlist: use comma-separated `hostname:port` values, with brackets around IPv6 literals.
- Upstream failure: LLM provider service applies the configured timeout/retry/breaker policy and returns a sanitized error.

`GuardConfig.Unreachable` (optional): returned for DNS, connect and TLS failures instead of `Unavailable`; the LLM client sets `LLM_PROVIDER_UNREACHABLE`.
