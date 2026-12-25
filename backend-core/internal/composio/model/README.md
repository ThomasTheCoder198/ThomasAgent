# Composio model

## Purpose
Domain types and rules of the org's Composio connection: `Connection` (the `composio_connections` row, never the key), `Settings`, `Session`, `Account`, toolkit validation (`NormalizeToolkits`), the Composio user id (`UserID`) the OD-2 default policy table of the meta tools (`DefaultPolicy`), `ValidToolName` (R3 provider name rule), `SyncResult` and `FromMCP` (names an MCP endpoint failure in Composio's codes). No I/O.

## Entry points
- `connection.go`, `policy.go`, `toolkit.go` (catalog view, auth/state enums and state derivation)
- `Connection.ReplaceToolkits` (a new toolkit list drops the stored session and its health), `ValidToolkitSlug`, `HeaderAPIKey` and the `Detail*` keys of Composio error details.

## Dependencies
- Uses: `mcp/model` (`DefaultPolicy`), `customapp/model` (`Policy`), `platform/mcpx` (`ToolAnnotations`), `internal/errors`
- Used by: `composio/service`, `composio/repository`, `composio/client`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/model -count=1`
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.

## Platform Composio credential

The platform key replaces per-org vault credentials (FB-4b). Configuration and migration behavior: [Composio service](../service/README.md#platform-composio-credential-2026-11-05).
