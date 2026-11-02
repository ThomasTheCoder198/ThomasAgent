# Composio service

## Purpose
Business rules of the org's Composio connection: key set/replace, toolkits, delete with cascade, session creation and reuse (`EnsureSession`), live accounts, the meta-tool sync (`Refresh`, via `customapp/toolsync`) and the run's MCP endpoint (`OpenEndpoint`, `RenewEndpoint`, `RecordFailure`). Transactions start and end here; REST calls run outside any transaction. Consumer-declared ports: `ConnectionRepository`, `ToolSourceRepository`, `SecretStore`, `SessionClient`, `TxRunner`, `AuditWriter`, and for `Refresh` (option `WithSync`) `ToolStore` and `ToolLister`.

## Entry points
- `composio_service.go`, `composio_sync.go`

## Dependencies
- Uses: `composio/client`, `composio/model`, `customapp/toolsync`, `platform/mcpx` (endpoint, fingerprint), `mcp/model` (secret value check), `platform/audit`, `platform/vault` (through the port)
- Used by: `composio/controller`, `cmd/core`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/service -count=1`
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
