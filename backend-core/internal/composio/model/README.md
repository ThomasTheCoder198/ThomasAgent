# Composio model

## Purpose
Domain types and rules of the org's Composio connection: `Connection` (the `composio_connections` row, never the key), `Settings`, `Session`, `Account`, toolkit validation (`NormalizeToolkits`), the Composio user id (`UserID`) and the OD-2 default policy table of the meta tools (`DefaultPolicy`). No I/O.

## Entry points
- `connection.go`, `policy.go`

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
