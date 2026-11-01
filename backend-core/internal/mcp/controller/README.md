# MCP controller

## Purpose
HTTP handlers of `/api/v1/orgs/{orgId}/mcp-servers`: read the request, call the service, write a DTO. `RequireOrg` has already scoped the request to the org.

## Entry points
- `MCPServerController` / `NewMCPServerController(service, maxBodyBytes)` (`server_controller.go`): `HandleListServers`, `HandleCreateServer` (201), `HandleGetServer`, `HandleUpdateServer`, `HandleDeleteServer` (204), `HandlePutSecret` (204, no body).

## Dependencies
- Uses: `mcp/service`, `mcp/dto`, `platform/httpx`, `internal/errors`
- Used by: `cmd/core` (`routes.go`)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/controller -count=1
```

## Conventions
- A malformed id is the same 404 `MCP_SERVER_NOT_FOUND` as a missing one, so ids never leak through validation errors.
- Bodies reject unknown fields (`httpx.DecodeJSON`); the secret is never part of a response.
