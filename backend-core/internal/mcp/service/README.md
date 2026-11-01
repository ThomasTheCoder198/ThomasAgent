# MCP service

## Purpose
The registry's business rules: validate, check the destination, write the `tool_sources` and `mcp_servers` rows and an audit row in one transaction. It never connects to the server.

## Entry points
- `MCPServerService` / `NewMCPServerService` (`server_service.go`): `List`, `Get`, `Create`, `Update`, `Delete`, `SetSecret`, `HeadersFor` (the dialer's `Endpoint.Headers` source). The constructor takes `CORE_MCP_PRIVATE_ALLOWLIST`.
- `ServerRepository`, `ToolSourceRepository`, `AgentSourceRepository`, `SecretStore`, `TxRunner`, `AuditWriter`: the ports the service declares (rule 2). In `cmd/core` they are `mcp/repository`, `customapp/repository` (`ToolRepo.InsertSource`, `AgentSourceRepo.DeleteForSource`), `vault.Store`, `postgres.NewTransactor` and `audit.NewWriter()`.
- `audit_events.go`: audit actions `mcp.server.created|updated|deleted|secret.set` (the last carries no value), target `mcp_server`.

## Dependencies
- Uses: `mcp/model`, `platform/outbound` (`ValidateStaticURL`), `platform/audit`, `auth/middleware` (`UserFromContext`, for the actor)
- Used by: `mcp/controller`

## Run & test
```bash
cd backend-core
go test ./internal/mcp/service -count=1
```
The tests use in-memory fakes and need no database; the SQL path is covered by `tests/integration/mcp_server_api_test.go`.

## Conventions
- The URL passes `outbound.ValidateStaticURL` without DNS (DNS is checked at call time, M3a R13); any failure is `MCP_DESTINATION_REJECTED`. A URL that is not an absolute http(s) URL is a `VALIDATION_FAILED` field error on `url` first.
- `Update` locks the row, merges the patch (`Server.Apply`), re-checks the destination only when the URL changed, and resets `status` to `unknown` when the URL, transport or auth kind changed. The stored secret is deleted only when the patch sends `clearSecret: true`.
- `Delete` hides the server, removes its source from every Agent, and deletes its secret, in one transaction.
- Audit metadata names changed fields, never values (a URL or header name may identify a customer). The actor is `user:<id>` from ctx, or `system`.
- `SetSecret` locks the server, writes the new vault row, points the server at it, then deletes the old row (the foreign key needs the pointer moved first). `HeadersFor` returns `http.Header{headerName: [value]}` with the name as stored, an empty header for non-header kinds, and treats a vanished secret row as `MCP_AUTH_REQUIRED`. The value lives only in the returned header: not in `Server`, audit metadata, errors or logs.
