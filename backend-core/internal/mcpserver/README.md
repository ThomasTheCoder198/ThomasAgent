# MCP server (per-Agent MCP endpoint)

## Purpose

Let outside apps (Claude Code, partner apps) call one Agent through MCP with a per-Agent bearer key the operator manages. It holds the key registry (operator API), bearer verification and the per-call limits; the `ask_agent` flow (`AskService`) and the listener. Spec: `docs/superpowers/specs/2026-11-12-agent-mcp-server-design.md`.

## Entry points

- `model/key.go`: `Key`, `KeyView`, `KeyStatus`, `KeyInput`/`KeyPatch` (`Optional[T]` tells absent from null), `NewSecret`, `HashSecret`, `IsSecretFormat`, `NormalizeInput`, `Key.ApplyPatch`, `ChangedFields`; `model/endpoint.go`: `EndpointRoute`, `EndpointURL`.
- `repository/key_repository.go`: `KeyRepo`. `GetByHash` is the only read that takes no tenant from ctx (authentication knows only the secret).
- `service/key_service.go`: `MCPKeyService` (`List`, `Create`, `Update`, `Revoke`; transactions and audit inside).
- `service/auth_service.go`: `MCPAuthService.Verify` (go-sdk `auth.TokenVerifier` signature) and `Caller`/`CallerFrom`. `service/limits.go`: `Limits.Check` (per-key rate, per-key daily cap, org/platform budget).
- `service/ask_service.go`: `AskService.Ask` (validate, `Limits.Check`, `ChatRunner.Begin`/`Follow`, progress ticker); `service/collect.go`: `collector` (events to `dto.AskOutput`), `FormatText`, `FormatToolError`; `dto/ask_dto.go`: `AskInput`/`AskOutput`/`AskSource` (the tool's input and output schemas derive from them).
- `controller/mcp_handler.go`: `NewMCPToolHandler` (bearer gate, then go-sdk `NewStreamableHTTPHandler` stateless with the one `ask_agent` tool); `controller/mcp_route.go`: `ServeMCP` (gin route adapter). Wiring in `cmd/core/mcp_server.go`.
- `dto/key_dto.go`, `controller/key_controller.go`: `/api/v1/orgs/{orgId}/agents/{agentId}/mcp-keys` (list, create, patch, revoke) under `RequireOrg`.

## Dependencies

- Uses: `platform/base62`, `platform/audit`, `platform/pagination`, `platform/postgres`, `platform/tenant`, `platform/config` (`MCPServerConfig`), named errors from `internal/errors`.
- Also: `platform/ratelimit` (`Peek`, `Allow`), the budget service (`CheckDaily`), `go-sdk/auth`.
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
- Authentication: every refusal (unknown, revoked, expired, other Agent's key, deleted Agent, platform tenant, malformed secret or path) is the same `invalidKeyError`, which unwraps to `auth.ErrInvalidToken` (go-sdk answers 401 + `WWW-Authenticate`) and `ErrMCPKeyInvalid`. The Agent is looked up on every call, so a deleted Agent ends the next call. Failures count per client address (`CORE_MCP_SERVER_AUTH_FAILURES_PER_IP_PER_MINUTE`); the address is read first with `Peek`, so a blocked address gets `RATE_LIMITED` without a key lookup. Redis errors fail closed. `last_used_at` is written at most once per `CORE_MCP_SERVER_LAST_USED_RESOLUTION`.
- The listener must `r.SetPathValue("agentId", ...)` before the verifier runs, and map `RATE_LIMITED` from `Verify` to HTTP 429 itself: go-sdk turns any error that is not `ErrInvalidToken` into 500.
- `Limits.Check` order: key rate (`RATE_LIMITED`, `retryAfterSeconds`), key daily cap, then org/platform budget; the last two are `MCP_BUDGET_EXCEEDED` with `details.scope` `key|org|platform` and `resetsAt`, never a spend figure. The cap is not read from the ledger when the key has none.
- `ask_agent`: the question is trimmed and bounded by `CORE_CHAT_MESSAGE_MAX_RUNES`; tenant and key come from the `Caller`, never the input; the run is `ChannelMCP` with the Agent's own model and `MaxKeyRuns = CORE_MCP_SERVER_MAX_CONCURRENT_PER_KEY`. The answer is the last text block (or the regenerated text); sources are kept only when cited as `[n]` and carry `n`, document name (file name, since the event title may be a section path) and page; `flaggedClaims` counts the flags of the returned text. A failed, cancelled or answerless run is an error with its catalog code, never an empty answer. `FormatToolError` writes `CODE: message (requestId)`, masking 5xx other than run outcomes as `INTERNAL_ERROR`.
- Listener: the gate verifies the key before any protocol work and writes refusals in the shared error format: every key problem is the same 401 `MCP_KEY_INVALID` with `WWW-Authenticate: Bearer` (also a missing or non-Bearer header), an address over its failure budget is 429 `RATE_LIMITED` with `Retry-After`, a store or limiter failure is a masked 5xx `INTERNAL_ERROR` + `requestId` (fail closed). go-sdk's `RequireBearerToken` only carries the verified `TokenInfo` into the protocol layer: it adds no `WWW-Authenticate` without scopes and answers any non-`ErrInvalidToken` error as a bare 500, so it cannot write the refusals.
- `ask_agent` results: success is a text block (`FormatText`) plus `structuredContent` (`AskOutput`, validated against the output schema). A domain failure is `isError` with text `CODE: message (requestId)` and no structured content (the handler's output type is `any` so the SDK does not validate an empty output); never a JSON-RPC error. `progressToken` in `_meta` turns on `notifications/progress` (status labels and a tick every `CORE_MCP_SERVER_PROGRESS_INTERVAL`).
- Metrics `core_mcp_server_requests_total{outcome}` (`ok`, `refused`, `failed`, `unauthorized`, `rate_limited`) and `core_mcp_server_request_seconds`; each ask logs `agent_id`, `mcp_key_id`, `outcome`, `duration_ms` and the request id, never the key, question or answer.

- `spendTodayUsd` is omitted for a member without `usage.read` (RBAC D12, `costmask`); `dailyCapUsd` is a setting and stays.
