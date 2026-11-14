# MCP server (per-Agent MCP endpoint)

## Purpose

Let outside apps (Claude Code, partner apps) call one Agent through MCP with a per-Agent bearer key the operator manages. This change set holds the key registry (operator API); bearer verification and limits come next to it, the `ask_agent` flow and the listener follow. Spec: `docs/superpowers/specs/2026-11-12-agent-mcp-server-design.md`.

## Entry points

- `model/key.go`: `Key`, `KeyView`, `KeyStatus`, `KeyInput`/`KeyPatch` (`Optional[T]` tells absent from null), `NewSecret`, `HashSecret`, `IsSecretFormat`, `NormalizeInput`, `Key.ApplyPatch`, `ChangedFields`; `model/endpoint.go`: `EndpointRoute`, `EndpointURL`.
- `repository/key_repository.go`: `KeyRepo`. `GetByHash` is the only read that takes no tenant from ctx (authentication knows only the secret).
- `service/key_service.go`: `MCPKeyService` (`List`, `Create`, `Update`, `Revoke`; transactions and audit inside).
- `dto/key_dto.go`, `controller/key_controller.go`: `/api/v1/orgs/{orgId}/agents/{agentId}/mcp-keys` (list, create, patch, revoke) under `RequireOrg`.

## Dependencies

- Uses: `platform/base62`, `platform/audit`, `platform/pagination`, `platform/postgres`, `platform/tenant`, `platform/config` (`MCPServerConfig`), named errors from `internal/errors`.
- Used by: `cmd/core` (container, `registerMCPKeyRoutes`).

## Run & test

```bash
cd backend-core
go test ./internal/mcpserver/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestMCPKey -p 1 -count=1
```

## Conventions

- A key is `mcp_` + 32 base62 characters. The table keeps its SHA-256 and an 8-character prefix; the secret is returned once, by `Create`, and appears in no list, log or audit row.
- Audit actions `mcp_key.created|updated|revoked` are written in the same transaction and carry the Agent id and field names only. A repeated revoke changes nothing and is not audited again.
- Tenant `default` never owns a key: the service answers `AGENT_NOT_FOUND`, and the table has a CHECK. Creating takes the Agent row lock so the per-Agent key limit cannot be passed by two concurrent creates; revoked keys do not count.
- A key is reachable only through its own Agent (`agent_id` and `tenant_id` in every query); other ids answer `MCP_KEY_NOT_FOUND`.
- "Today" (calls and spend) is the UTC day. Calls are distinct runs in `llm_usage`; spend is `sum(cost_usd)`.
