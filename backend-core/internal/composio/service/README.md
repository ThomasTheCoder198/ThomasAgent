# Composio service

## Purpose
Business rules of the org's Composio connection: key set/replace, toolkits, delete with cascade, session creation and reuse (`EnsureSession`), live accounts. Transactions start and end here; REST calls run outside any transaction. Consumer-declared ports: `ConnectionRepository`, `ToolSourceRepository`, `SecretStore`, `SessionClient`, `TxRunner`, `AuditWriter`.

## Entry points
- `composio_service.go`

## Dependencies
- Uses: `composio/client`, `composio/model`, `mcp/model` (secret value check), `platform/audit`, `platform/vault` (through the port)
- Used by: `composio/controller`, `cmd/core`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/service -count=1`
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
