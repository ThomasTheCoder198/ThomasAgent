# MCP client

## Purpose
Reaches an org's MCP server for the registry: builds the dial target with the server's auth and lists its tools in one short session. It also makes the tool calls of a chat run (`RunCaller`). It holds no business rule and no database access.

## Entry points
- `MCPToolClient` / `NewMCPToolClient(dialer, headers, listTimeout, log)` (`tool_client.go`): `Endpoint(server)` (URL, transport and a per-request `Headers` func) and `ListTools(ctx, server)` (connect, list every page, close).
- `RunCallerFactory` / `NewRunCallerFactory(dialer, servers, headers, marker, maxOutputChars, toolLog, log)` and `RunCaller` (`run_caller.go`, M3b 3b.3-2): one caller per chat run, `ExternalCaller` of the chat service. `Call(ctx, tool, input)` opens at most one session per server (concurrent first calls wait for the one dial), reads the server row again at dial time and calls `tools/call` with the original tool name and the output cap. `Close` ends every session and refuses further calls. Sessions are dialled with the run's context, not the call's, because the transport keeps the dial context for the session's life; the tool deadline is mcpx's (`CORE_MCP_TOOL_TIMEOUT`). A server that fails with `MCP_UNAVAILABLE` or `MCP_AUTH_REQUIRED` (dial or call) is remembered for the run (R8, 3b.3-3): later calls return the same error without dialling, and `StatusMarker.MarkUnreachable` writes the health once (a failed write is logged, never replaces the tool's error). `MCP_TOOL_FAILED`, a bad response and a Stop do not drop the server; a closed caller marks nothing. A Stop stays `context.Canceled`; a deadline becomes `MCP_UNAVAILABLE`.
- `OAuthDiscovery` / `NewOAuthDiscovery(httpClient, maxResponseBytes, timeout, log)` (`oauth_discovery.go`, 3b.4-1): `Discover(ctx, server)` probes the server without credentials, follows the 401 `resource_metadata` challenge (or the RFC 9728 well-known paths) to the protected resource metadata and on to the RFC 8414 authorization server metadata, and returns `OAuthMetadata`; `Register(ctx, meta, redirectURL)` does RFC 7591 registration as a public client (`ThomasAgent`, `token_endpoint_auth_method none`, code + refresh grants) and returns only the client id. Failures are `MCP_OAUTH_FAILED`; a guard refusal stays `MCP_DESTINATION_REJECTED`, an unreachable host, or one that stalls past `timeout` (`CORE_MCP_TOOL_TIMEOUT`; the shared client has no overall timeout of its own), `MCP_UNAVAILABLE`.
- `OAuthTokenClient.Refresh(ctx, TokenRefresh)` (3b.4-3): the refresh-token grant through the guarded client; a refusal is `MCP_OAUTH_FAILED` without the server's text; the log line (`op=refresh`) carries no token. `RunCallerFactory` takes `WithOAuthRenewal(TokenRenewer)`: a 401 at connect of an `oauth` server renews the token and reconnects once (never a `tools/call`).
- Composio (3b.5-3): `NewRunCallerFactory(..., WithComposio(ComposioSessions))` lets the same caller serve the org's Composio tools (`tool.Kind == composio`). There is no server row: `ComposioSessions` (the Composio service) hands the endpoint (`OpenEndpoint`), replaces a dead session (`RenewEndpoint`, once: an MCP 404/410 at connect or on a call renews, redials and retries once) and stores health (`RecordFailure`, once per run); the entry is keyed by the source id. Errors are Composio codes (`COMPOSIO_REJECTED` for a refused key, `COMPOSIO_UNAVAILABLE` otherwise, including a second dead session); both drop the source for the run like R8. `tool.call` metrics use label `composio`.
- `ServerReader`, `ToolLogger`: ports the run caller declares; the registry service and `calllog.Logger` implement them.
- `HeaderSource`: the port the client declares for the auth header; `mcp/service.MCPServerService.HeadersFor` implements it.

## Dependencies
- Uses: `platform/mcpx` (`Dialer`, `Endpoint`), the go-sdk `oauthex` package (`ParseWWWAuthenticate` only; its fetchers insist on https or loopback, which the private allowlist replaces), `mcp/model`, `platform/logging`, `internal/errors`
- Uses also: `platform/calllog`, `customapp/model` (`OfferedExternalTool`)
- Used by: `cmd/core` (it is the `ToolLister` of `mcp/service.MCPSyncService`, and the run caller factory of the chat worker)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/client -count=1
```

## Conventions
- The client never holds a database transaction: the caller lists first and writes after.
- One `mcp call` log line per call (`server` slug, `op`, `status`, `duration_ms`, `tool_count` or `error_code`; `request_id` comes from the context). It never carries a header value, a URL path or anything the server returned (R17). `X-Request-Id` is not sent to MCP servers: the transport is `outbound.Instrument` with `TargetMCP` and no propagation.
- A tool call writes one `mcp call` line (`server`, `tool`, `status`, `duration_ms`, `error_code`) and one `tool.call` line through `calllog` with `MetricLabel: "mcp"`, so `tool_calls_total` has bounded `mcp`/`mcp` labels. Neither line carries input, output, URL or header.
- Every discovery and registration request goes through the guarded `target="mcp"` client, whatever origin a document names (the guard checks each URL and address, so a private metadata URL needs its host:port in `CORE_MCP_PRIVATE_ALLOWLIST`). Bodies are capped at `CORE_MCP_MAX_RESPONSE_BYTES`, redirects are refused, the issuer and the resource must match what was asked for, and the authorization server must advertise PKCE `S256`. The `mcp oauth` log line carries `op`, `server` slug, `duration_ms`, `status` and `error_code`; never a URL, token or client id.
- The auth header is decrypted by the registry on each request, so a session never caches a secret.
- `OAuthTokenClient` / `NewOAuthTokenClient(httpClient, timeout, log)` (`oauth_token.go`, 3b.4-2): `AuthorizationURL(req)` (response_type=code, client_id, redirect_uri, S256 challenge of the verifier, state, scope, RFC 8707 `resource`) and `Exchange(ctx, req)` through `golang.org/x/oauth2` over the guarded `target="mcp"` client. A public client puts `client_id` in the form body; with a secret the library picks the style. An authorization-server error body is never relayed: it becomes `MCP_OAUTH_FAILED`. The boundary log (`mcp oauth`, op `exchange`) carries duration and code, never the code, verifier or token.
