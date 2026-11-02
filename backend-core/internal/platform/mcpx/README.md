# MCP client platform

## Purpose

Owns MCP discovery and calls through the official Go SDK, transport confinement, bounded responses, result mapping,
and deterministic tool fingerprints. Tenant lookup, vault access, run session caching, policy, audit and boundary
logging belong to consumers. No inputs, outputs, credentials, URLs or SDK diagnostics are logged here.

## Entry points

- `NewDialer(httpClient, config.MCPConfig, log) Dialer`; `Dialer.Connect(ctx, Endpoint) (Session, error)`.
- `Session.ListTools(ctx)` follows every cursor through `ListMaxPages`; a partial list is never returned on failure.
- `Session.CallTool(ctx, name, json.RawMessage)` accepts only JSON objects and a required `WithMaxOutputChars` option; `Close()` releases the SDK session.
- `Endpoint.Headers(ctx)` resolves current credentials on every GET, POST and DELETE, including SSE POST endpoints.
- `ConvertResult(*mcp.CallToolResult, maxChars int) CallResult` is pure: newline-joined text (structured JSON fallback),
  a rune cap, escaped data delimiters, structured UI content or sanitized attachment placeholders. Tool errors expose
  at most 500 control-free runes in `ToolMessage`. `isError` also returns `ErrMCPToolFailed` from `CallTool`.
- `Fingerprint(Tool)` hashes canonical JSON of name, description, schema and annotations with SHA-256.
- `GuardConfig(cfg)` supplies the MCP-specific outbound error mapping for the composition root.

## Dependencies

- Uses `github.com/modelcontextprotocol/go-sdk v1.8.0`, platform config/outbound and catalog errors.
- Used by the MCP registry, Composio and run callers in subsequent M3b tasks.
- Injected HTTP clients **must** use `outbound.NewGuardedClient(GuardConfig(cfg))`, optionally wrapped with
  `outbound.Instrument(..., "mcp", recorder, false)`. The guard enforces HTTPS/private allowlists and checks DNS at
  call time. Passing nil builds this guard directly. The endpoint wrapper always rejects redirects and origin changes,
  strips `X-Request-Id`, disables cookies, and bounds response bodies (including unknown content lengths).

## Run & test

From `backend-core`:

```bash
go test ./internal/platform/mcpx/... -count=1 -race
golangci-lint run ./internal/platform/mcpx/...
```

Tests use only `httptest` and in-process SDK servers; pagination alone uses a handwritten JSON-RPC fixture.
The real-stack smoke flow uses `task up:sample-mcp`, a throwaway Go program calling `get_time`, then
`task down:sample-mcp`. No database, testcontainers, UI or LLM is involved.

## Conventions

SDK signatures verified with `go doc` before implementation:

- `mcp.NewClient(*mcp.Implementation, *mcp.ClientOptions) *mcp.Client`.
- `(*mcp.Client).Connect(context.Context, mcp.Transport, *mcp.ClientSessionOptions) (*mcp.ClientSession, error)`.
- `mcp.StreamableClientTransport{Endpoint, HTTPClient, MaxRetries, DisableStandaloneSSE, MaxEventSize}` and
  `mcp.SSEClientTransport{Endpoint, HTTPClient, MaxEventSize}` implement `mcp.Transport`.
- `(*mcp.ClientSession).ListTools(context.Context, *mcp.ListToolsParams) (*mcp.ListToolsResult, error)`.
- `(*mcp.ClientSession).CallTool(context.Context, *mcp.CallToolParams) (*mcp.CallToolResult, error)`.
- `(*mcp.ClientSession).Close() error` is idempotent and concurrency safe.
- `mcp.Tool.InputSchema` and `mcp.CallToolResult.StructuredContent` are `any`; `CallToolParams.Arguments` accepts
  `json.RawMessage`; `jsonrpc.Error` exposes `Code`. SDK annotations use plain booleans for read-only and idempotent
  hints, so their wire absence becomes false; destructive/open-world pointers preserve absence.
- Tests use `mcp.NewServer`, `(*mcp.Server).AddTool`, `mcp.NewStreamableHTTPHandler`, and `mcp.NewSSEHandler`.

The client identifies as `thomas-core` with the module build version (`dev` for a local build). It explicitly negotiates
protocol `2025-11-25`, using `initialize` instead of the SDK's newer stateless discovery fallback. Automatic reconnect,
standalone Streamable HTTP SSE notifications, multi-round-trip requests, sampling and elicitation are disabled.
The caller refreshes tool lists explicitly. A handshake timer remains separate from the SSE session lifetime.
Tool calls inherit the caller deadline and add `ToolTimeout`. The caller owns `ListTools` and close deadlines.

`CallTool(ctx, name, input, WithMaxOutputChars(n))` requires the cap: the run passes `ChatConfig.ToolOutputMaxChars`, and a
call without it fails with `VALIDATION_FAILED` (mcpx keeps no copy of the chat default). `ConvertResult` takes the same cap. Payloads are wrapped once in `<tool_output>` (`OutputOpen`/`OutputClose` are exported: the chat run strips this wrapper and applies its own, with the tool name, so the model never reads a nested one).

Fingerprint hashes the whole tool definition with `platform/canonicaljson`, the same helper behind M3a `InputSHA256`.

- A 404 or 410 from the endpoint is still `MCP_UNAVAILABLE`, now with `details.reason = "session_gone"`; `IsSessionGone(err)` lets a consumer that stores a session in the URL (Composio, R12) replace it once. Any other 4xx and 5xx stay plain unavailability.
