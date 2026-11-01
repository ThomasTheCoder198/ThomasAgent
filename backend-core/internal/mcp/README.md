# MCP servers (domain)

## Purpose
The org's registry of MCP servers (M3b, spec §6.1/§11): add a server, rename it, change its URL, transport or auth, delete it, and keep tenants apart. 3b.2-1 does not connect to anything: the UI calls `test` and `refresh` (later tasks) to reach the server and sync its tools. Each server owns one `tool_sources` row (`kind='mcp'`), the id an Agent enables.

## Entry points
- `controller/` HTTP for `/api/v1/orgs/{orgId}/mcp-servers` (list, create, get, patch, delete) and `PUT .../{serverId}/secret` (header auth value, write-only).
- `service/` `MCPServerService`: validation, the outbound destination check, transactions, audit.
- `repository/` SQL for `mcp_servers`. The shared `tool_sources`, `tools` and `agent_tool_sources` rows stay owned by `customapp/repository` (index R1).
- `dto/` request and response JSON. `model/` the `Server` type, its validation and `ModelToolName`.

## Dependencies
- Uses: `customapp/repository` (through consumer-declared ports), `platform/outbound` (`ValidateStaticURL`), `platform/vault`, `platform/audit`, `platform/mcpx` (the `Transport` type), `auth/middleware` (actor)
- Used by: `cmd/core` (container and routes)

## Run & test
```bash
cd backend-core
go test ./internal/mcp/... -count=1
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run "TestMCPServerAPI|TestMCPServerSecret" -count=1 -p 1 -timeout 20m
```

## Conventions
- Every query is scoped by `tenant.ID(ctx)`; another org's id is `MCP_SERVER_NOT_FOUND`, the same as an unknown or malformed one. The `default` tenant has no org routes (`RequireOrg`) and the table refuses it.
- Delete is soft (`deleted_at`): the slug is free again, the source leaves every Agent, the vault secret is deleted, and the tools' rows stay but every tool query hides them.
- Secrets are write-only: the API says `hasSecret`, never the value or the secret id. `PUT .../secret` (header-auth servers only, 1..4096 bytes, no control characters) encrypts under the org tenant with the vault (row-bound AAD), replaces the previous row in the same transaction and resets `status` to `unknown`. `service.HeadersFor` decrypts on every session start, never caches, and answers `MCP_AUTH_REQUIRED` for a header server without a secret.
