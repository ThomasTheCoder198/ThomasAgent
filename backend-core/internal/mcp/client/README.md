# MCP client

## Purpose
Reaches an org's MCP server for the registry: builds the dial target with the server's auth and lists its tools in one short session. It holds no business rule and no database access; calls to tools in a run arrive with 3b.3.

## Entry points
- `MCPToolClient` / `NewMCPToolClient(dialer, headers, listTimeout, log)` (`tool_client.go`): `Endpoint(server)` (URL, transport and a per-request `Headers` func) and `ListTools(ctx, server)` (connect, list every page, close).
- `HeaderSource`: the port the client declares for the auth header; `mcp/service.MCPServerService.HeadersFor` implements it.

## Dependencies
- Uses: `platform/mcpx` (`Dialer`, `Endpoint`), `mcp/model`, `platform/logging`, `internal/errors`
- Used by: `cmd/core` (it is the `ToolLister` of `mcp/service.MCPSyncService`)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/client -count=1
```

## Conventions
- The client never holds a database transaction: the caller lists first and writes after.
- One `mcp call` log line per call (`server` slug, `op`, `status`, `duration_ms`, `tool_count` or `error_code`; `request_id` comes from the context). It never carries a header value, a URL path or anything the server returned (R17). `X-Request-Id` is not sent to MCP servers: the transport is `outbound.Instrument` with `TargetMCP` and no propagation.
- The auth header is decrypted by the registry on each request, so a session never caches a secret.
