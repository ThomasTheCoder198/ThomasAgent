# Composio (domain)

## Purpose
The org's Composio connection (M3b, spec §6.1/§11, index R11–R13, OD-3): the platform API key, the org toolkits it may use and the Tool Router session core opens for it. One connection per org. The first toolkit update creates the org's tool source and connection. DELETE removes its tools and Agent enablements without changing the platform key.


Sessions (3b.5-2), the meta-tool sync and the Composio tools in a run (3b.5-3) are here; the connect flow and the accounts rewrite are 3b.5-4.

## Entry points
- `controller/` HTTP for `/api/v1/orgs/{orgId}/composio`: settings, compatible `PUT` (`{toolkits}`), delete, refresh, live accounts, toolkit catalog/status/connect/disconnect. The org comes from `RequireOrg`; the client never names the org.
- `service/` `ComposioService`: catalog paging and caching, uncached org account state, enable/connect/disconnect rules, session reuse, meta-tool refresh and run endpoint handling. Transactions, audit and the platform key stay server-side.
- `client/` `RESTClient` and `CatalogClient`: session, toolkit catalog, live connected accounts, authorization link and account deletion. `GuardConfig` is the outbound SSRF policy. `ToolLister` lists the MCP endpoint's tools for `Refresh`.
- `repository/` SQL for `composio_connections` (and the delete of the org's composio `tool_sources` row). The shared `tools` and `agent_tool_sources` rows stay owned by `customapp/repository` (index R1).
- `dto/` request and response JSON. `model/` `Connection`, `Settings`, toolkit catalog/status/state types, toolkit validation, the OD-2 `DefaultPolicy` table, `ValidToolName` (R3), `SyncResult`, `FromMCP` (MCP failure to Composio code).

## Dependencies
- Uses: `platform/outbound` (SSRF guard, metrics `target="composio"`), `platform/audit`, `platform/config` (`ComposioConfig`), `customapp/model` (`Policy`), `mcp/model` (`DefaultPolicy`), `auth/middleware` (actor)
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
- The deployment key is injected into the service, never persisted or returned by the API. Restart core and worker after rotation.
- `configured` reports platform key presence. `PUT /composio` (each toolkit `^[a-z0-9_]{1,64}$`, at most `CORE_COMPOSIO_MAX_TOOLKITS`, repeats dropped) always clears `session_id`/`mcp_url`; `session_toolkits` keeps the toolkits the old session served, so `HasSession` is false until a new session matches the wanted toolkits.
- `EnsureSession` uses the injected key, creates a session through REST only when none matches (outside any transaction: a slow call holds no row lock), then stores `session_id`, `mcp_url`, `session_toolkits` and `status='ok'`. A failure stores `status` `rejected` (401/403/other 4xx or a refused MCP origin) or `unavailable` (5xx, 429, network, timeout) with the catalog code, in its own write under `WithoutCancel`. Old sessions are never deleted remotely (R12, S3).
- `GET /composio/accounts` still calls `EnsureSession` first when toolkits are set, so listing accounts also opens and verifies the session.
- REST (R11, R12): `POST {base}/api/v3.1/tool_router/session` with header `x-api-key` and body `{user_id, toolkits:{enable}, instant:false}`; accounts from `GET {base}/api/v3/connected_accounts?user_ids=`. The returned MCP URL must have the origin of `CORE_COMPOSIO_BASE_URL` or one in `CORE_COMPOSIO_MCP_ORIGINS`, else `COMPOSIO_REJECTED` — the key is never sent anywhere else. Redirects are never followed (a 3xx is `COMPOSIO_REJECTED`). 401/403/other 4xx → `COMPOSIO_REJECTED`; 5xx, 429, network, timeout → `COMPOSIO_UNAVAILABLE`. No response text enters an error.
- Observability (R17): one `composio call` log line per REST call (`op`, `status`, `duration_ms`, `error_code`; `request_id` from the context) with no key, session id, MCP URL or user id. `X-Request-Id` is not sent to Composio (`outbound.Instrument` with `TargetComposio`, no propagation). Audit: `composio.toolkits.updated` (`toolkits`), `composio.deleted`; never the key.
- `GET`/`PUT /composio` and `POST .../refresh` answer `Settings` with `tools`: the stored meta tools by name in the MCP server's tool shape (`customapp/dto.ToolResponse`; `modelName` = `name`, R3), `[]` before the first refresh.
- `GET .../toolkits` pages the catalog and joins a live account read for the page. `?connected=true` instead builds a complete cursor page from the org's enabled toolkit list plus all live accounts, independent of catalog cache/order, and keeps only toolkits the org can use (ACTIVE account, needs re-auth, or enabled no-auth); an OAuth/API-key toolkit with no account or only a sign-in in progress is `available`. `GET .../toolkits/{slug}` returns one live status. `POST .../connect` enables the toolkit and returns a validated callback link only when authorization is needed. `DELETE .../account` deletes every account for that toolkit before removing it from the session; a failed upstream deletion leaves the toolkit enabled for retry. With no account it only removes the slug, so the UI uses it to withdraw an abandoned Connect. Stale list entries (no account, no sign-in younger than `CORE_COMPOSIO_CONNECT_LINK_TTL`, not no-auth; catalog-unreadable ones are kept) are pruned by the next Connect/Disconnect, do not count against the limit, and are left out of `GET /composio` `toolkits`. Pruning never deletes an account.
- The catalog cache is per core process, keyed by search/category/cursor/limit, with typed TTL and entry limits. It contains only platform-wide toolkit metadata; org account state is fetched live. The default enabled-toolkit cap is 50; these entries do not add Agent tools because the Tool Router session exposes the same meta-tool set.
- Sync (3b.5-3, R6): `Refresh` opens the session (`OpenEndpoint`: Streamable HTTP, `x-api-key`, the key read once and closed over), lists every page of `tools/list` through the shared MCP dialer (guard, same-origin rule, metrics `target="mcp"`) and reconciles with `customapp/toolsync` (shared with the MCP sync): new tools take the OD-2 table (`COMPOSIO_SEARCH_TOOLS`, `COMPOSIO_GET_TOOL_SCHEMAS`, `COMPOSIO_MANAGE_CONNECTIONS` auto; `COMPOSIO_MULTI_EXECUTE_TOOL` ask; `COMPOSIO_REMOTE_BASH_TOOL`, `COMPOSIO_REMOTE_WORKBENCH` off; an unknown meta tool follows the annotation rule), a changed fingerprint sets `needs_review` and keeps the operator's policy, a tool no longer listed is marked missing, an unchanged list writes nothing. Names are verbatim (R3); an empty or provider-refused name is dropped (counted, one `composio tools dropped` line). Audit `tool.discovered`/`tool.changed`/`tool.missing` with `metadata.source=composio`. A failure is a Composio code (`COMPOSIO_REJECTED` for a refused key, else `COMPOSIO_UNAVAILABLE`) and is stored on the connection.
- Stale session (R12): an MCP 404/410 (`mcpx.IsSessionGone`) at connect or mid-run replaces the stored session once (`RenewEndpoint(staleRef)` clears it only if it is still the one the caller saw, so concurrent runs create one session) and retries once; a second dead answer is `COMPOSIO_UNAVAILABLE`.
- In a run: the Composio tools are offered after the MCP tools (R18, names verbatim), run by `mcp/client.RunCaller` with `WithComposio(service)` (no server row: the source id is the run's key), and audited with `source composio` and the org's `toolkits` (R17). A source that is down is dropped for the run (`data-status` key `composio_unavailable`), its health stored on the connection.

- Connect-link rule (D2): `rewriteConnectResult` treats only a URL as a connect link when its field name contains `redirect`, `connect`, `oauth`, `authoriz`, `auth_url`, `login`, `signin` or `link` (any case), when it sits in a text item's prose, or when it is on a `CORE_COMPOSIO_CONNECT_HOSTS` host under any key (the key list is a guess at Composio's names, so the host check keeps an unexpected key from leaking the link to the model); a JSON string inside a text item is parsed and walked by key, so an ACTIVE answer with `html_url` passes; it must be https on `CORE_COMPOSIO_CONNECT_HOSTS` or the whole result is refused (`MCP_TOOL_FAILED`, reason `connect_host`). Other URLs (an ACTIVE account's `html_url`, avatars) are ordinary tool data: the result is returned unchanged and they may reach the model (public profile links, no capability).

## Platform Composio credential

The platform key replaces per-org vault credentials (FB-4b). Configuration and migration behavior: [Composio service](service/README.md#platform-composio-credential-2026-11-05).


## FB-1b collections
Settings/refresh/toolkit responses omit tool arrays; `GET .../composio/tools?cursor&limit` returns tenant-scoped stored tools in name/id order, without calling upstream Composio. No connection yields an empty page.
