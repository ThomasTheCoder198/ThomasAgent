# MCP repository

## Purpose
SQL for `mcp_servers` and `mcp_oauth_clients`. It holds no business rule and scopes every method by the tenant in ctx.

## Entry points
- `NewMCPRefreshRepo().RefreshCandidates(ctx, db)`: system-level plain read of live `(tenant_id, id)` pairs ordered by tenant and server ID, skipping `oauth` servers whose status is `auth_required` (R10: no grant to probe with until the operator reconnects). It holds no transaction or row lock across network work; the refresh re-reads each candidate using its tenant context.
- `ServerRepo` / `NewMCPServerRepo` (`server_repository.go`): `List` (by slug), `Get`, `GetForUpdate` (locks the live row), `Insert`, `Update`, `UpdateStatus` (a probe's status, error code and check time, nothing else), `SoftDelete`.

- `OAuthClientRepo` / `NewOAuthClientRepo` (`oauth_repository.go`): `Get`, `UpsertMetadata` (keeps the client id and secret reference only while the issuer is unchanged), `SetClientID` (only while none is stored), `SetCredentials`. `server_repository.go` also reads the public `client_id` into `Server.OAuthClientID`.

## Dependencies
- Uses: `mcp/model`, `platform/postgres`, `platform/tenant`, `platform/mcpx`, `internal/errors`
- Used by: `mcp/service`

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run TestMCPServerAPI -count=1 -p 1 -timeout 20m
```

## Conventions
- A deleted server (`deleted_at`) is invisible to every read and write; a missing, deleted or foreign id is `MCP_SERVER_NOT_FOUND`.
- A unique violation on insert is `MCP_SERVER_SLUG_TAKEN` (the partial unique index covers live rows of a tenant). The service runs it in the same transaction as the `tool_sources` insert, so a refused create leaves no source row.
- `toolCount` is a `COUNT` over the source's `tools` that are not `missing`; `header_name` and `last_error_code` are NULL in the table and empty strings in the model.
- `OAuthStateRepo` (`oauth_state_repository.go`, 3b.4-2): `Insert`, `Consume` (delete-returning by state and user; the one method that does not scope by the ctx tenant, because the callback learns the tenant from the row), `DeleteExpired`, `DeleteForServer`. `OAuthTokenRepo` (`oauth_token_repository.go`): `Get`, `Upsert`, `Delete` over the token references. `OAuthClientRepo.Delete` returns the removed row so its client secret can be deleted.


## Organization deletion

RefreshCandidates excludes organizations in deleting state; tenant write fencing also rejects an already selected refresh that races deletion.


## Organization restore window (2026-11-14)

Refresh candidates exclude deleted_at organizations as well as started purges.
