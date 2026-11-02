# MCP servers (domain)

## Purpose
The org's registry of MCP servers (M3b, spec §6.1/§11): add a server, rename it, change its URL, transport or auth, delete it, and keep tenants apart. Registering a server does not connect to anything: the UI then calls `test` (probe, no tool stored) and `refresh` (sync `tools/list` into `tools` with fingerprints and review, 3b.2-3). Each server owns one `tool_sources` row (`kind='mcp'`), the id an Agent enables.

## Entry points
- `controller/` HTTP for `/api/v1/orgs/{orgId}/mcp-servers` (list, create, get with tools, patch, delete), `PUT .../{serverId}/secret` (header auth value, write-only), `POST .../{serverId}/test` and `POST .../{serverId}/refresh`.
- `service/` `MCPServerService` (validation, the outbound destination check, transactions, audit, `HeadersFor`) and `MCPSyncService` (`Test`, `Refresh`, `Detail`).
- `client/` `MCPToolClient`: the dial target of a server with its auth and one short `tools/list` session.
- `service/MCPRefreshJob`: worker job `mcp-servers.refresh` every `CORE_MCP_REFRESH_INTERVAL` (1h), using the periodic runner's Redis lock, request ID and metrics. It reads live candidates across tenants without locks, then refreshes sequentially under each candidate's tenant context; one failure does not stop other servers. Connect and paginated list use `CORE_MCP_CONNECT_TIMEOUT` and `CORE_MCP_TOOL_TIMEOUT`. The interval also bounds the whole sweep and its lock. Summary log: `mcp servers refreshed` (`count` successful, `failed`, `duration_ms`).
- `repository/` SQL for `mcp_servers`. The shared `tool_sources`, `tools` and `agent_tool_sources` rows stay owned by `customapp/repository` (index R1).
- `dto/` request and response JSON. `model/` the `Server` type, its validation and `ModelToolName`.

## Dependencies
- Uses: `customapp/repository` (through consumer-declared ports; the shared `tools` rows, including `UpsertExternal`), `customapp/model`, `platform/outbound` (`ValidateStaticURL`), `platform/vault`, `platform/audit`, `platform/mcpx` (dialer, `Fingerprint`), `auth/middleware` (actor)
- Used by: `cmd/core` (container and routes)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/... -count=1
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run "TestMCPServerAPI|TestMCPServerSecret|TestMCPToolSync" -count=1 -p 1 -timeout 20m
```

## Conventions
- Every query is scoped by `tenant.ID(ctx)`; another org's id is `MCP_SERVER_NOT_FOUND`, the same as an unknown or malformed one. The `default` tenant has no org routes (`RequireOrg`) and the table refuses it.
- Delete is soft (`deleted_at`): the slug is free again, the source leaves every Agent, the vault secret is deleted, and the tools' rows stay but every tool query hides them.
- Secrets are write-only: the API says `hasSecret`, never the value or the secret id. `PUT .../secret` (header-auth servers only, 1..4096 bytes, no control characters) encrypts under the org tenant with the vault (row-bound AAD), replaces the previous row in the same transaction and resets `status` to `unknown`. `service.HeadersFor` decrypts on every session start, never caches, and answers `MCP_AUTH_REQUIRED` for a header server without a secret.
- Sync (R6): `Refresh` lists every page outside any transaction, then one transaction locks the server row, diffs by tool name and writes: a new tool takes the R5 default policy (`readOnlyHint` and not `destructiveHint` → `auto`, else `ask`; never public), a changed fingerprint stores the new definition and sets `needs_review` (the policy is untouched and the tool is not offered until the operator sets `reviewed`, or changes its policy), a tool the server no longer lists is marked `missing` (row and policy stay). One audit row per new/changed/missing tool (`tool.discovered|changed|missing`, metadata `{serverId, tool, fingerprint}`); an identical sync writes no tool row and no audit row. A tool that returns is un-missed; a failed probe records `status` (`unreachable`, `auth_required`, `error`) in its own transaction and leaves the tools alone.
- `Test` writes only `status`, `last_error_code` and `last_checked_at` and answers 200 with `ok=false` and the catalog code when the server cannot be used. `Refresh` failures are 502/409/400 and keep their code in the body (`httpx.FailExposing`).
- `HeadersFor` re-reads the server row on every call (a rotated secret, renamed header or delete applies to the next request, coordinator ruling for 3b.2-3).
- OAuth servers require authentication until token refresh lands in 3b.4; the sweep records `auth_required` and continues without anonymous network access.
