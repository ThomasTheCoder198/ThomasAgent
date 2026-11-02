# MCP servers (domain)

## Purpose
The org's registry of MCP servers (M3b, spec §6.1/§11): add a server, rename it, change its URL, transport or auth, delete it, and keep tenants apart. Registering a server does not connect to anything: the UI then calls `test` (probe, no tool stored) and `refresh` (sync `tools/list` into `tools` with fingerprints and review, 3b.2-3). Each server owns one `tool_sources` row (`kind='mcp'`), the id an Agent enables.

## Entry points
- `controller/` HTTP for `/api/v1/orgs/{orgId}/mcp-servers` (list, create, get with tools, patch, delete), `PUT .../{serverId}/secret` (header auth value, write-only), `POST .../{serverId}/test` and `POST .../{serverId}/refresh`.
- `service/` `MCPServerService` (validation, the outbound destination check, transactions, audit, `HeadersFor`) and `MCPSyncService` (`Test`, `Refresh`, `Detail`).
- `client/` `MCPToolClient`: the dial target of a server with its auth and one short `tools/list` session.
- `service/MCPRefreshJob`: worker job `mcp-servers.refresh` every `CORE_MCP_REFRESH_INTERVAL` (1h), using the periodic runner's Redis lock, request ID and metrics. It reads live candidates across tenants without locks, then refreshes sequentially under each candidate's tenant context; one failure does not stop other servers. Connect and paginated list use `CORE_MCP_CONNECT_TIMEOUT` and `CORE_MCP_TOOL_TIMEOUT`. The interval also bounds the whole sweep and its lock. Summary log: `mcp servers refreshed` (`count` successful, `failed`, `duration_ms`).
- `repository/` SQL for `mcp_servers`. The shared `tool_sources`, `tools` and `agent_tool_sources` rows stay owned by `customapp/repository` (index R1).
- OAuth (M3b.4, OD-1): `client/OAuthDiscovery` and `service/OAuthService` find an `oauth` server's authorization server (RFC 9728 -> RFC 8414), register core by dynamic client registration (RFC 7591, public client, PKCE) and store it in `mcp_oauth_clients`; `PATCH` takes an operator-entered `oauthClientId` / write-only `oauthClientSecret` when the server has no registration endpoint. Authorization, the callback and token refresh are 3b.4-2 and 3b.4-3.
- `dto/` request and response JSON. `model/` the `Server` type, its validation and `ModelToolName`.

## Dependencies
- Uses: `customapp/repository` (through consumer-declared ports; the shared `tools` rows, including `UpsertExternal`), `customapp/model`, `platform/outbound` (`ValidateStaticURL`), `platform/vault`, `platform/audit`, `platform/mcpx` (dialer, `Fingerprint`), `auth/middleware` (actor)
- Used by: `cmd/core` (container and routes)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/... -count=1
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run "TestMCPServerAPI|TestMCPServerSecret|TestMCPToolSync|TestMCPOAuth|TestMigrations_MCP" -count=1 -p 1 -timeout 20m
```

## Conventions
- Every query is scoped by `tenant.ID(ctx)`; another org's id is `MCP_SERVER_NOT_FOUND`, the same as an unknown or malformed one. The `default` tenant has no org routes (`RequireOrg`) and the table refuses it.
- Delete is soft (`deleted_at`): the slug is free again, the source leaves every Agent, the vault secret is deleted, and the tools' rows stay but every tool query hides them.
- Secrets are write-only: the API says `hasSecret`, never the value or the secret id. `PUT .../secret` (header-auth servers only, 1..4096 bytes, no control characters) encrypts under the org tenant with the vault (row-bound AAD), replaces the previous row in the same transaction and resets `status` to `unknown`. `service.HeadersFor` decrypts on every session start, never caches, and answers `MCP_AUTH_REQUIRED` for a header server without a secret.
- Sync (R6): `Refresh` lists every page outside any transaction, then one transaction locks the server row, diffs by tool name and writes: a new tool takes the R5 default policy (`readOnlyHint` and not `destructiveHint` → `auto`, else `ask`; never public), a changed fingerprint stores the new definition and sets `needs_review` (the policy is untouched and the tool is not offered until the operator sets `reviewed`, or changes its policy), a tool the server no longer lists is marked `missing` (row and policy stay). One audit row per new/changed/missing tool (`tool.discovered|changed|missing`, metadata `{serverId, tool, fingerprint}`); an identical sync writes no tool row and no audit row. A tool that returns is un-missed; a failed probe records `status` (`unreachable`, `auth_required`, `error`) in its own transaction and leaves the tools alone.
- `Test` writes only `status`, `last_error_code` and `last_checked_at` and answers 200 with `ok=false` and the catalog code when the server cannot be used. `Refresh` failures are 502/409/400 and keep their code in the body (`httpx.FailExposing`).
- `HeadersFor` re-reads the server row on every call (a rotated secret, renamed header or delete applies to the next request, coordinator ruling for 3b.2-3).
- OAuth servers require authentication until a token exists: `HeadersFor` answers `MCP_AUTH_REQUIRED` (3b.4-2 stores the token; the bearer is then sent), so `test`, `refresh` and the sweep record `auth_required` without sending the MCP request anonymously. Discovery sends its own single unauthenticated probe (`initialize` POST, or a GET for SSE) to read the 401 challenge, never an MCP session.
- Discovery runs from `Test` and `Refresh` (so also the sweep) only when an `oauth` server fails with `MCP_AUTH_REQUIRED`. A discovery failure replaces the answer: `MCP_OAUTH_FAILED` (bad or mismatched metadata, no PKCE S256, no 401 challenge, registration refused); a refusal by the SSRF guard keeps `MCP_DESTINATION_REJECTED`. It stores the metadata every time (so a moved authorization server is noticed) but registers only while no `client_id` is stored. A changed issuer drops the old client id and its vault secret.
- Tables (migration `20261102000003_mcp_oauth.sql`): `mcp_oauth_clients` (metadata, nullable `client_id`, `client_secret_id`), `mcp_oauth_tokens` and `mcp_oauth_states` (written by the authorization flow, 3b.4-2). All are pinned to the server's tenant by a composite key; deleting the server cascades.
- Changing an OAuth server's URL or auth kind purges its OAuth rows and secrets (tokens, client, pending states) in the same transaction: they belong to the old resource and authorization server, and the old bearer token must never reach a new URL; the next test rediscovers and the operator connects again.
- Authorization flow (3b.4-2): `POST /api/v1/orgs/{orgId}/mcp-servers/{id}/oauth/start` answers `{authorizationUrl}` (S256 PKCE from a vaulted verifier, RFC 8707 `resource`, a 32-byte single-use `state` bound to tenant, server and user, valid for `CORE_MCP_OAUTH_STATE_TTL`). `GET /api/v1/mcp/oauth/callback` sits in the session group with no org: the state names the tenant (R19), a state that is unknown, expired or another user's is a 400 `MCP_OAUTH_FAILED`, any later outcome redirects to `/tools/mcp/{serverId}?oauth=ok` or `?oauth=error&code=<catalog code>`. Tokens go to the vault (`mcp_oauth_tokens` holds only references), the status resets to `unknown` and `mcp.server.oauth.connected` is audited without a token.
- `CORE_MCP_OAUTH_REDIRECT_URL` must be the browser-facing callback URL (where the operator's session cookie lives, normally the frontend origin that proxies `/api/v1`); the OAuth routes need it set.
- Delete purges the server's OAuth tokens, client secret and pending states (and their vault secrets) in its transaction. Abandoned states of an org are purged when that org starts another authorization; refresh and expiry come in 3b.4-3 (an expired access token is sent as is and the server's 401 becomes `MCP_AUTH_REQUIRED`).
