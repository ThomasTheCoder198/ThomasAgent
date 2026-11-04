# MCP controller

## Purpose
HTTP handlers of `/api/v1/orgs/{orgId}/mcp-servers`: read the request, call the service, write a DTO. `RequireOrg` has already scoped the request to the org.

## Entry points
- `MCPServerController` / `NewMCPServerController(service, sync, maxBodyBytes, opts...)` (`WithOAuth(oauthService)` lets `PATCH` carry `oauthClientId` and `oauthClientSecret`: a request of OAuth fields goes to the OAuth service alone and mixing them with server fields is a 400, so no request is half-applied across two transactions; the secret is never part of a response) (`server_controller.go`): `HandleListServers`, `HandleCreateServer` (201), `HandleGetServer` (the server with its tools), `HandleTestServer` (200, `ok=false` + `errorCode` on failure), `HandleRefreshServer` (the server with its tools; 502 `MCP_UNAVAILABLE` keeps its code), `HandleUpdateServer`, `HandleDeleteServer` (204), `HandlePutSecret` (204, no body).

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
- Bodies reject unknown fields (`httpx.DecodeJSON`); the secret is never part of a response. `HandlePutSecret` answers a value with a control byte (CR, LF, NUL, DEL) as 400 `VALIDATION_FAILED` with `fields: [{field: "value", code: "INVALID"}]`; the service validates before any write (`mcpmodel.ValidateSecretValue`, shared with the Composio key).
- `OAuthController` / `NewOAuthController(oauth)` (`oauth_controller.go`, 3b.4-2): `HandleStart` (`POST …/mcp-servers/{id}/oauth/start`, org-scoped) answers `{authorizationUrl}`; `HandleCallback` (`GET /api/v1/mcp/oauth/callback`, session only, no org) redirects to `/tools/mcp/{serverId}?oauth=ok|error` once the state is valid and answers 400 otherwise. Mount the callback in the session group, outside `RequireOrg`.

## Paging
`HandleListServers` takes `cursor` + `limit` (shared `CORE_PAGINATION_*` bounds) and answers `meta.page`; order `slug, id`. `NewMCPServerController` takes the `pagination.Limits` before the options.


## FB-1b collections
Server GET/refresh responses are metadata only; stored tools are fetched through paged `GET .../mcp-servers/{id}/tools`. Internal sync/runtime readers retain complete tool sets.
