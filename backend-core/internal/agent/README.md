# Agent

## Purpose

Agents are an org's assistants: a name, instructions, optional per-role model overrides and exactly one ragx Knowledge Base. The domain owns the `agents` table and the org-scoped Agents API (`/api/v1/orgs/{orgId}/agents`). Every operation requires the org from trusted context; public input never chooses a tenant.

## Entry points

The domain follows the same layers as every core domain; a request flows `controller → service → repository`, and `model` and `dto` are plain types.

| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only: read the request, call one service, write a DTO | `AgentController.HandleCreateAgent` |
| `dto/` | JSON request and response types and their conversions to `model` types | `CreateAgentRequest`, `UpdateAgentRequest`, `AgentResponse` |
| `service/` | Business rules and transactions: KB and model checks, audit | `AgentService`, `KnowledgeBaseLookup`, `ModelResolver` |
| `repository/` | SQL only (`XRepo` interface + implementation) | `AgentRepo` / `NewAgentRepo` |
| `model/` | Domain types and their rules | `Agent`, `AgentInput`, `AgentPatch`, `Agent.Apply`, `IsOverridable` |

`cmd/core/container.go` builds the repository, service and controller; `cmd/core/routes.go` registers the five routes inside the `RequireOrg` group.

## Dependencies

- Uses: `platform/ragx` (KB lookup), `llmprovider` (`ResolveModel`, `FitsRole`), `platform/audit`, `platform/postgres` (DBTX, `WithTransaction`), `platform/tenant`, `platform/httpx`, named catalog errors.
- Used by: `cmd/core`, `internal/conversation` (conversations reference an agent) and the M2 chat runtime.

## Run & test

```bash
cd backend-core
go test ./internal/agent/... -count=1 -p 1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestAgentHTTP_ -p 1 -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run "TestChatRepositories|TestChatMigration" -p 1 -count=1
```

## Conventions

- Every row carries `tenant_id` and is read under the tenant in ctx (the org, set by `RequireOrg`), never under a client parameter.
- The agent name is unique per org; a duplicate becomes `CONFLICT` on `name`.
- `kb_id` has no foreign key: the KB lives in ragx and is validated there under the org's own token. Rules for the KB, overrides and audit are in `service/README.md`.
- `ListAgents` (repo) reads one keyset page oldest first (`created_at, id`), so the first agent of the first page is the chat default; `AgentService.List(params, q)` pages it and `ListAll` walks every page for internal callers (eval setup). `q` is a case-insensitive name filter.

## Member limits (RBAC B6, plan D11)
- `effectiveChatModel {displayName} | null` is on every agent response (list, get, create, update), for every caller. `AgentService` fills `model.Agent.EffectiveChatModel` through `ModelResolver` (`ResolveModel` for the Agent's `chat.default` pin, else `Resolve(chat.default)` for the org/platform role), the same order a run uses; a model that does not resolve gives null and never fails a read. A list resolves each distinct model once.
- `modelOverrides` is admin-only. The **controller** refuses a non-empty map from an org member on create and patch with `FORBIDDEN` and `details.fields[0] = {field: "modelOverrides", code: "FORBIDDEN"}` (a `null` value, which removes a pin, counts as non-empty; `{}` is allowed), before the service runs. A member's response always carries `modelOverrides: {}`: the field is emptied in the DTO, not in the service, because the chat run reads the real pins through `AgentService.Get`.
