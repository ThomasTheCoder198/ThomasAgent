# Composio (domain)

## Purpose
The org's Composio connection (M3b, spec §6.1/§11, index R11–R13, OD-3): its API key, the toolkits it may use and the Tool Router session core opens for it. One connection per org. The first `PUT /composio/key` creates the org's `tool_sources` row (`kind='composio'`) — the id an Agent enables — and its `composio_connections` row; `DELETE /composio` removes both with the tools and Agent enablements, and the key.

This task (3b.5-2) stops at the session. Syncing the meta tools, offering them in a run and the connect flow are 3b.5-3 and 3b.5-4.

## Entry points
- `controller/` HTTP for `/api/v1/orgs/{orgId}/composio`: `GET` (state), `PUT` (`{toolkits}`), `DELETE`, `PUT .../key` (write-only), `GET .../accounts` (live connected accounts). The org comes from `RequireOrg`; there is no id in the path.
- `service/` `ComposioService`: `Settings`, `SetKey`, `SetToolkits`, `Delete`, `EnsureSession`, `Accounts` (validation, transactions, vault, audit, session reuse).
- `client/` `RESTClient` (`NewComposioRESTClient`): `CreateSession`, `ListConnectedAccounts`; `GuardConfig` is its SSRF policy.
- `repository/` SQL for `composio_connections` (and the delete of the org's composio `tool_sources` row). The shared `tools` and `agent_tool_sources` rows stay owned by `customapp/repository` (index R1).
- `dto/` request and response JSON. `model/` `Connection`, `Settings`, toolkit validation, the OD-2 `DefaultPolicy` table.

## Dependencies
- Uses: `platform/vault` (the key), `platform/outbound` (SSRF guard, metrics `target="composio"`), `platform/audit`, `platform/config` (`ComposioConfig`), `customapp/model` (`Policy`), `mcp/model` (`ValidateSecretValue`, `DefaultPolicy`), `auth/middleware` (actor)
- Used by: `cmd/core` (container and routes)

## Run & test
```bash
cd backend-core
go test ./internal/composio/... -count=1
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run TestComposioAPI -count=1 -p 1 -timeout 20m
```

## Conventions
- Tenancy (rule 11): every query is scoped by `tenant.ID(ctx)`. The Composio `user_id` is `thomas-org-<tenant_id>` (OD-3), set by core; a client parameter never names it, so one org cannot read another's connected accounts. An org without a connection gets `configured:false` on read and `COMPOSIO_NOT_CONFIGURED` (409) on `PUT /composio` and `GET /composio/accounts`; `DELETE` of nothing is a no-op 204.
- The key is write-only: `GET /composio` says `hasKey`, never the value. It is stored in the vault under the org tenant, read from the vault for every Composio call and never cached or logged. Replacing it keeps the source and the connection, drops the stored session (made with the old key) and resets `status` to `unknown`.
- `configured` means a key is stored and at least one toolkit is enabled. `PUT /composio` (each toolkit `^[a-z0-9_]{1,64}$`, at most `CORE_COMPOSIO_MAX_TOOLKITS`, repeats dropped) always clears `session_id`/`mcp_url`; `session_toolkits` keeps the toolkits the old session served, so `HasSession` is false until a new session matches the wanted toolkits.
- `EnsureSession` reads the key, creates a session through REST only when none matches (outside any transaction: a slow call holds no row lock), then stores `session_id`, `mcp_url`, `session_toolkits` and `status='ok'`. A failure stores `status` `rejected` (401/403/other 4xx or a refused MCP origin) or `unavailable` (5xx, 429, network, timeout) with the catalog code, in its own write under `WithoutCancel`. Old sessions are never deleted remotely (R12, S3).
- Interim (until 3b.5-3's `POST /composio/refresh`): `GET /composio/accounts` calls `EnsureSession` first when toolkits are set, so listing accounts also opens and verifies the session.
- REST (R11, R12): `POST {base}/api/v3.1/tool_router/session` with header `x-api-key` and body `{user_id, toolkits:{enable}, instant:false}`; accounts from `GET {base}/api/v3/connected_accounts?user_ids=`. The returned MCP URL must have the origin of `CORE_COMPOSIO_BASE_URL` or one in `CORE_COMPOSIO_MCP_ORIGINS`, else `COMPOSIO_REJECTED` — the key is never sent anywhere else. Redirects are never followed (a 3xx is `COMPOSIO_REJECTED`). 401/403/other 4xx → `COMPOSIO_REJECTED`; 5xx, 429, network, timeout → `COMPOSIO_UNAVAILABLE`. No response text enters an error.
- Observability (R17): one `composio call` log line per REST call (`op`, `status`, `duration_ms`, `error_code`; `request_id` from the context) with no key, session id, MCP URL or user id. `X-Request-Id` is not sent to Composio (`outbound.Instrument` with `TargetComposio`, no propagation). Audit: `composio.key.set` (`created`), `composio.toolkits.updated` (`toolkits`), `composio.deleted`; never the key.
