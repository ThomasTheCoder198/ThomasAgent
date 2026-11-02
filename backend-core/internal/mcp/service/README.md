# MCP service

## Purpose
The registry's business rules: validate, check the destination, write the `tool_sources` and `mcp_servers` rows and an audit row in one transaction (`MCPServerService`, which never connects), and probe and sync a server's tools (`MCPSyncService`).

## Entry points
- `MCPServerService` / `NewMCPServerService` (`server_service.go`): `List`, `Get`, `Create`, `Update`, `Delete`, `SetSecret`, `HeadersFor` (the dialer's `Endpoint.Headers` source). The constructor takes `CORE_MCP_PRIVATE_ALLOWLIST`.
- `MCPSyncService` / `NewMCPSyncService(servers, tools, lister, tx, audit, now)` (`sync_service.go`): `Detail` (server with stored tools and model names), `Test`, `Refresh`. Ports: `ToolLister` (`mcp/client.MCPToolClient`) and `ToolStore` (`customapp/repository.ToolRepo`: `ListBySourceWithDetails`, `UpsertExternal`). The diff of listed against stored tools (new, changed, missing, R6) is `customapp/toolsync.Reconcile`, shared with the Composio refresh; this service supplies the annotation policy rule (R5) and its audit hook.
- `NewMCPRefreshJob(candidates, db, sync, log, now)` (`refresh_job.go`): sequential cross-tenant worker sweep, delegating each refresh to the tenant-scoped sync. It returns the successful count, continues after server failures, and stops scheduling servers when the job context expires. Candidate-read failures and cancellation are returned to the periodic runner. Individual failures are logged once by the job, with code, server ID and duration; its worker-only tool client disables duplicate outbound logs while retaining transport metrics.
- `OAuthService` / `NewOAuthService(servers, clients, discovery, secrets, tx, audit, redirectURL, opts...)` (`oauth_service.go`, 3b.4-1; the authorization flow lives in `oauth_flow.go`, 3b.4-2: `WithAuthorizationFlow(OAuthFlow{States, Tokens, Exchanger, StateTTL, Now})` enables `Start`, `Callback`, `AccessToken` and `Purge`): `Discover(ctx, server)` stores the authorization server metadata and registers core when no client id is stored and the server offers registration (`CORE_MCP_OAUTH_REDIRECT_URL` is required for that, else `MCP_OAUTH_FAILED`); `SetClient(ctx, id, patch)` stores an operator's `oauthClientId` and write-only secret (vault) for an `oauth` server that was discovered first (else 409). `MCPSyncService` takes it as `WithOAuthDiscovery(oauth)`.
- `ServerRepository`, `ToolSourceRepository`, `AgentSourceRepository`, `SecretStore`, `TxRunner`, `AuditWriter`: the ports the service declares (rule 2). In `cmd/core` they are `mcp/repository`, `customapp/repository` (`ToolRepo.InsertSource`, `AgentSourceRepo.DeleteForSource`), `vault.Store`, `postgres.NewTransactor` and `audit.NewWriter()`.
- `audit_events.go`: audit actions `mcp.server.created|updated|deleted|secret.set` (the last carries no value), `mcp.server.oauth.registered`, `mcp.server.oauth.connected` (no token) and `mcp.server.oauth.client.set` (metadata only: `secretSet` says whether a secret was sent, never its value), target `mcp_server`; `tool.discovered|changed|missing` (sync, target `tool`).

## Dependencies
- Uses: `mcp/model`, `platform/outbound` (`ValidateStaticURL`), `platform/audit`, `auth/middleware` (`UserFromContext`, for the actor)
- Used by: `mcp/controller`

## Run & test
```bash
cd backend-core
go test ./internal/mcp/service -count=1
```
The tests use in-memory fakes and need no database; the SQL path is covered by `tests/integration/mcp_server_api_test.go` and `mcp_tool_sync_test.go` (an in-process go-sdk server).

## Conventions
- The URL passes `outbound.ValidateStaticURL` without DNS (DNS is checked at call time, M3a R13); any failure is `MCP_DESTINATION_REJECTED`. A URL that is not an absolute http(s) URL is a `VALIDATION_FAILED` field error on `url` first.
- `Update` locks the row, merges the patch (`Server.Apply`), re-checks the destination only when the URL changed, and resets `status` to `unknown` when the URL, transport or auth kind changed. The stored secret is deleted only when the patch sends `clearSecret: true`.
- `Delete` hides the server, removes its source from every Agent, and deletes its secret, in one transaction.
- `HeadersFor` of an OAuth server sends `Authorization: Bearer <access token>` from `OAuthService.AccessToken` (`WithOAuthTokens`); without a stored token (or without that option) it answers `MCP_AUTH_REQUIRED`; a probe records that status without sending the MCP request anonymously. The sync then calls `OAuthService.Discover` (network, outside any transaction; it stores in its own) and a discovery failure becomes the answer. Registration runs outside the transaction too; two racing registrations keep the first client id (`SetClientID` only writes while none is stored).
- `SetClient` replaces the client id and secret reference together: a new client id without a new secret drops the old secret, because a secret belongs to the id it was issued for. It resets the server's status to `unknown`.
- Audit metadata names changed fields, never values (a URL or header name may identify a customer). The actor is `user:<id>` from ctx, or `system`.
- `SetSecret` locks the server, writes the new vault row, points the server at it, then deletes the old row (the foreign key needs the pointer moved first). `HeadersFor` re-reads the server row (the caller's copy may be stale) and returns `http.Header{headerName: [value]}` with the name as stored, an empty header for non-header kinds, and treats a vanished secret row as `MCP_AUTH_REQUIRED`. The value lives only in the returned header: not in `Server`, audit metadata, errors or logs.
- `MarkUnreachable(ctx, id, code)` (3b.3-3) is how a chat run records that it lost a server: status `auth_required` for `MCP_AUTH_REQUIRED`, `unreachable` for `MCP_UNAVAILABLE`, with the code as `last_error_code`; it writes in its own transaction under `WithoutCancel`, so a Stop cannot lose it.
- `Refresh` and `Test` keep the network call outside every transaction and write health through `ServerRepo.UpdateStatus` (it touches no operator-edited column, so a probe never overwrites a concurrent PATCH). If the endpoint, transport, auth kind, header name or secret changed while the list was in flight, the refresh is `CONFLICT` and stores nothing, so one server's tools are never stored under another endpoint. A probe the caller abandoned (cancelled context) records nothing.
- `Callback` consumes the state first (single use, same user only; the delete commits even for an expired state), then works under the tenant stored in it: vault reads and writes are bound to that tenant, so a forged tenant cannot decrypt anything. The code exchange runs outside any transaction. `Purge` (used by `Delete`) removes tokens, client and states before their vault secrets, because the foreign keys point at the secrets.
