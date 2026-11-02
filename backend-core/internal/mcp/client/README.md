# MCP client

## Purpose
Reaches an org's MCP server for the registry: builds the dial target with the server's auth and lists its tools in one short session. It also makes the tool calls of a chat run (`RunCaller`). It holds no business rule and no database access.

## Entry points
- `MCPToolClient` / `NewMCPToolClient(dialer, headers, listTimeout, log)` (`tool_client.go`): `Endpoint(server)` (URL, transport and a per-request `Headers` func) and `ListTools(ctx, server)` (connect, list every page, close).
- `RunCallerFactory` / `NewRunCallerFactory(dialer, servers, headers, marker, maxOutputChars, toolLog, log)` and `RunCaller` (`run_caller.go`, M3b 3b.3-2): one caller per chat run, `ExternalCaller` of the chat service. `Call(ctx, tool, input)` opens at most one session per server (concurrent first calls wait for the one dial), reads the server row again at dial time and calls `tools/call` with the original tool name and the output cap. `Close` ends every session and refuses further calls. Sessions are dialled with the run's context, not the call's, because the transport keeps the dial context for the session's life; the tool deadline is mcpx's (`CORE_MCP_TOOL_TIMEOUT`). A server that fails with `MCP_UNAVAILABLE` or `MCP_AUTH_REQUIRED` (dial or call) is remembered for the run (R8, 3b.3-3): later calls return the same error without dialling, and `StatusMarker.MarkUnreachable` writes the health once (a failed write is logged, never replaces the tool's error). `MCP_TOOL_FAILED`, a bad response and a Stop do not drop the server; a closed caller marks nothing. A Stop stays `context.Canceled`; a deadline becomes `MCP_UNAVAILABLE`.
- `ServerReader`, `ToolLogger`: ports the run caller declares; the registry service and `calllog.Logger` implement them.
- `HeaderSource`: the port the client declares for the auth header; `mcp/service.MCPServerService.HeadersFor` implements it.

## Dependencies
- Uses: `platform/mcpx` (`Dialer`, `Endpoint`), `mcp/model`, `platform/logging`, `internal/errors`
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
- The auth header is decrypted by the registry on each request, so a session never caches a secret.
