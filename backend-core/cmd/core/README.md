# Core command

M7 7.2-2: `registerWidgetRoutes` mounts the registry and operator visitor list/conversation/transcript/erase handlers inside `RequireOrg`. `newVisitorService` injects the widget/visitor repositories, transactor, audit writer, existing Redis chat control bus, conversation page default and chat finish timeout.

## Purpose

`cmd/core` is the entrypoint that assembles configuration, logging, telemetry and
platform clients, then starts the command chosen on the CLI. Domain features
belong in `internal/`; this folder owns process startup and shutdown.

## Entry points

`main.go` only calls `runProcess` and translates its result to the process exit
code. The work is divided by responsibility so startup can be read without
mixing it with HTTP, migration or worker logic.

| File              | Responsibility                                                                                                                                                      |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `main.go`         | Enter the executable and return its exit code after cleanup finishes.                                                                                               |
| `command.go`      | `runProcess` handles signals and exit errors; `executeCommand` validates and dispatches the CLI command.                                                            |
| `runtime.go`  | `newCoreRuntime` assembles config, logger and telemetry; `shutdownTelemetry` bounds cleanup by the configured timeout.                                              |
| `connections.go`  | `openPostgres` and `openRedis` open clients; `recordDependencyFailure` sanitizes diagnostics and logs failures once.                                                |
| `container.go`    | Composition root, one container per layer like gim-core: `ClientContainer` → `RepositoryContainer` → `ServiceContainer` → `ControllerContainer`. `newLedgerService` builds the cost ledger that the run loop (`RunDeps.Ledger`) and the model Test share; `newBudgetService` builds the `BudgetService` that the run loop (`RunDeps.Budget`: the daily check behind `ChatChecks.CheckBudget` in the API, the run cap in `core worker`) and the budget routes share. |
| `server.go`       | `serveHTTP` opens Postgres and Redis, builds dependencies, starts the HTTP server and its background jobs. |
| `routes.go`       | Registers every path, method and per-route middleware on the Gin engine; ordinary routes carry request deadlines and future stream routes mount separately. The public `GET /.well-known/jwks.json` (OD-1: App token keys, no session, `LimitRequestDuration` and the engine's access log) is registered on the engine beside the health routes; `GET /api/v1/apps/signing-keys` is in the session group. |
| `session_purge.go` | Runs the scheduled cross-tenant expired-session purge with its own job request id. |
| `approval_sweep.go` | The periodic job `tool-approvals.expire` (M3a R4): every `CORE_TOOL_APPROVAL_SWEEP_INTERVAL`, within `CORE_TOOL_APPROVAL_SWEEP_TIMEOUT`, it runs `ApprovalService.ExpireDue`, which expires the approvals nobody decided and cancels their parked runs. `core worker` registers it next to the session and conversation purges (`workerJobs`), and `newChatStore` gives it the `ChatStore` as the `ParkedRunExpirer`. |
| `conversation_purge.go` | Runs the scheduled cross-tenant inactive-conversation purge with its own job request id, count, duration and outcome metric. |
| `migrate.go`      | `applyMigrations` applies or rolls back migrations; `reportMigrationStatus` logs each returned status row.                                                          |
| `worker.go`       | `core worker`: the outbox relay, the periodic jobs, the `chat.runs` consumer (group `chat-run-workers`, one handler per run through `chatRunConsumer`) and `/healthz`, `/readyz` (also needs that group to exist), `/metrics`. The chat executor is the run loop (`chat/service.RunService`), built by `initWorkerRunService` from the vault key, the app signing key and the clients, and given `newCustomAppService` as `RunDeps.AppTools` (the Agent's App tools, M3a; `core serve` passes nil because it never executes a run). It also wires `RunDeps.ExternalCalls` through `newExternalCallerFactory` (the MCP run caller: server row and auth header read through the registry on every dial, `ClientContainer.MCPDialer`, `CallLog`, cap `CORE_CHAT_TOOL_OUTPUT_MAX_CHARS`); `core serve` passes nil. |
| `healthcheck.go`  | `checkHTTPHealth` checks the local HTTP liveness endpoint for Docker.                                                                                               |
| `eval.go`, `eval_flags.go`, `eval_deps.go` | `core eval <setup\|estimate\|run\|jev-sweep\|export-candidates>` (M6 6.1-5 to 6.1-7): flag parsing, dispatch and the shared services; `estimate`, `run` and `jev-sweep` validate the judge before opening a database. Export needs no judge and accepts output only in the real `docs/golden` directory, with linked directories refused. Module doc: `internal/eval/README.md`. `task core:eval -- <args>` runs it from `backend-core` (default paths `../docs/golden/...`). |

Organization routes (`GET`/`POST /api/v1/orgs`, `GET`/`PATCH /api/v1/orgs/{orgId}`, `POST /api/v1/orgs/{orgId}/provision`) sit in the session group of `routes.go`. `middlewares.organizations` carries the `OrganizationLookup` that `RequireOrg` uses on org-scoped routes. The Custom App registry routes (`GET`/`POST /api/v1/orgs/:orgId/apps`, `GET`/`DELETE …/apps/:appId`, `POST …/apps/:appId/versions/:versionId/activate`, `PATCH …/tools/:toolId` (App and MCP tools), `GET`/`PUT …/agents/:agentId/tool-sources`, `GET …/tool-calls`; `internal/customapp`, M3a) are in `registerOrgRoutes`, behind the same `RequireOrg`; `container.go` builds `AppService` from `customapprepository.NewAppRepo()`/`NewToolRepo()`/`NewAgentSourceRepo()`/`NewToolCallRepo()`, `agentLookup` (`agent_lookup.go`: the agent repository's tenant-scoped `GetAgent`, the service's `AgentReader`), `postgres.NewTransactor(pool)`, `audit.NewWriter()`, `cfg.CustomApp`, the constant `kbToolCountStatic` (4 KB tools, replaced by the ragx manifest's count in 3a.4-2) and `cfg.Chat.MaxTools`. They share the `/apps/` prefix with the ragx proxy: gin matches the static `ragx` segment first, so `/apps/ragx/*path` still reaches the proxy, and the layer packages of the appproxy domain are imported as `proxycontroller`, `proxyservice` and `proxymodel` to leave `app*` for the registry. The app proxy route `/api/v1/orgs/:orgId/apps/ragx/*path` (`appProxyRoute`, the six methods from `proxymodel.ForwardedMethods()`) sits behind `LimitRequestDuration` → `RequireSession` (CSRF) → `RequireOrg`, in that order. The organization service takes its attempts from `CORE_RAGX_PROVISION_ATTEMPTS`, not `CORE_RETRY_MAX_ATTEMPTS`. The MCP server registry routes (`GET`/`POST /api/v1/orgs/:orgId/mcp-servers`, `GET`/`PATCH`/`DELETE …/mcp-servers/:serverId`; `internal/mcp`, M3b 3b.2-1) are in `registerOrgRoutes` too; `container.go` builds `MCPServerService` from `mcprepository.NewMCPServerRepo()`, the Custom App tool and Agent-source repositories (shared `tool_sources` rows), `vault.NewStore(cipher)`, `postgres.NewTransactor(pool)`, `audit.NewWriter()` and `CORE_MCP_PRIVATE_ALLOWLIST`. `PUT …/secret` (3b.2-2), `POST …/test` and `POST …/refresh` (3b.2-3) are registered too; the services are `MCPServerService` and `MCPSyncService` (over `mcpclient.NewMCPToolClient(ClientContainer.MCPDialer, MCPServerService, CORE_MCP_TOOL_TIMEOUT, log)`, so the auth header is read through the registry on every request). `ClientContainer.MCPDialer` comes from `newMCPDialer`: the SSRF guard (`mcpx.GuardConfig`) inside `outbound.Instrument` with `TargetMCP` and no request-id propagation (MCP servers are third parties, R17). The OAuth routes stay `x-status: planned` in `core.v1.yaml` until 3b.4.

`ClientContainer.KBManifest` (`ragx.KBManifest` over `Ragx.GetManifest`, TTL `CORE_RAGX_MANIFEST_TTL`, limits from `CORE_CUSTOM_APP_*`) is the source of the run loop's KB tools (`RunDeps.KBTools`) and its `Count` backs `kbToolCount(…)`, the per-Agent tool cap input of `newCustomAppService` (static 4 until a run has fetched the manifest). `ClientContainer.CustomApp` supplies the signed Custom App tool caller. `newAppHTTPClient` wraps the SSRF guard in `outbound.Instrument` with `TargetApp` and request-id propagation; the dial uses `CustomApp.ConnectTimeout`, while each tool's context bounds its full call. `customAppToolLogger` preserves real app/tool names in logs and marks calls so their metric labels stay `custom`/`custom`. `core worker`'s run service receives it as `RunDeps.Apps`, plus `audit.NewWriter()` and the pool as `RunDeps.Audit` / `AuditDB` for the `tool.call` audit rows; `core serve` builds its run service without them because it only runs the pre-run checks.

Budget routes (`GET`/`PUT /api/v1/budget`, `POST /api/v1/budget/raise-today`, plan M4.1) are in the session group too, and the org budget routes (`GET`/`PUT /api/v1/orgs/{orgId}/budget`, `POST /api/v1/orgs/{orgId}/budget/raise-today`, M6 6.2-5) are in `registerOrgRoutes` behind `RequireOrg`; `container.go` builds `BudgetService` from the pool, `BudgetRepo`, `UsageRepo` (as its `SpendReader`), `cfg.Budget` and `time.Now`, and hands the same service to `RunDeps.Budget` for the API's `RunService` (the chat route refuses a send over the daily cap with 402 before any run exists) and for the worker's (it stops a run at the run cap, `RUN_BUDGET_EXCEEDED`).

The platform Usage summary (`GET /api/v1/usage`) is registered on the session group (R11); `UsageService` uses the UTC range config and the explicit optional `orgId` filter to aggregate ledger and tool-step data.

The business routes (org model roles, agents and conversations) are registered in the same `RequireOrg` group. `container.go` also exposes `ServiceContainer.ChatStore`, the persistence port of the run, and `ServiceContainer.ChatService`, the API side of a chat run (`newChatService`: begin, relay, stop; it publishes the one job a run just enqueued with an `OutboxRelay` that never loops, reads the run stream with a `runstream.Reader` and stops runs through `control.Bus`). `ServiceContainer.SteerService` queues steer texts on the same bus; the worker needs nothing extra to drain them, because its `control.Bus` subscription (`worker.go`) already carries them to the run.

The Jobs routes (`GET .../jobs/dead-letters`, `POST .../jobs/dead-letters/replay`, `DELETE .../jobs/dead-letters/:source/:entryId`, `GET .../jobs/ingest-summary`; `internal/jobs`, M4.2) are in the same `RequireOrg` group. `ServiceContainer.DeadLetterService` is built from core's Redis (`platformjobs.NewDeadLetters`), the ragx `Caller` and `CORE_JOBS_DEAD_LETTER_PAGE_LIMIT`. The collection test's fake ragx answers the dead letter list and the ingest summary so the Jobs folder's statuses do not depend on ragx.

The chat stream route `POST /api/v1/orgs/:orgId/chat` is registered in its own group **outside** `LimitRequestDuration` (a run outlives `CORE_HTTP_REQUEST_TIMEOUT`), behind the same `RequireSession` and `RequireOrg`; `POST /api/v1/orgs/:orgId/runs/:runId/stop` and `…/steer` are normal JSON routes in the org group, as is the Run Inspector read `GET /api/v1/orgs/:orgId/runs/:runId/inspector` (`inspectorcontroller.RoutePath`; `ServiceContainer.InspectorService` gets `CORE_PHOENIX_URL` for its trace links). `TestRoutes_TheChatStreamIsOutsideTheRequestDurationLimit` pins the first two; `TestRoutes_SteerKeepsTheRequestDurationLimitBehindSessionCSRFAndOrg` pins steer. `api_collection_test.go` runs the generated Postman collection against an isolated real core with a small in-process fake ragx (provisioning and the collection KB read only; other KB IDs return `KB_NOT_FOUND`), so its organization ends `ready` and the Agents folder passes `RequireOrg`.

The CLI dispatches `serve` through `runProcess` ? `executeCommand` ? `serveHTTP`. Compose and the Dockerfile both invoke `core serve`. The same compiled `core` executable serves three roles in Compose: `migrate`
exits after preparing the database, `serve` runs the API, and `worker` runs the
outbox worker. Separate processes give the API and worker independent lifetimes;
Compose starts them only after migration succeeds. `healthcheck` is a short
probe launched by Docker against the API process.

### Widget listener (M7 7.3-1)
`CORE_WIDGET_ENABLED=true` (default false; it also gates the widget secrets in config validation) starts a second `http.Server` on `CORE_WIDGET_LISTEN_ADDR` beside the main one (`widget_server.go`: `serveListeners`, `widgetEngine`, `registerWidgetListenerRoutes`). It shares the request-id, access-log, metrics and recovery middleware but mounts only `/public/v1/widgets/:key/{config,sessions,visitor}`: no session, CSRF, `/api/v1`, health or JWKS route, and the main listener mounts no `/public` or `/widget` route. If either listener fails to start (port clash) the other is stopped and core exits. `ServiceContainer.WidgetServices` groups the registry, visitor and public services; the public one (limiter keys under `thomas:widget:`) and `ControllerContainer.PublicWidgetController` are nil while the widget is disabled.

## Dependencies

- Uses: `internal/errors`, platform config, logging, telemetry, httpx, postgres, redisx, jobs, and embedded migrations.
- Used by: the backend Docker image, Compose `core`/`migrate`/`core-worker` services, and local CLI commands.

## Run & test

`TestAPI_GeneratedPostmanCollection` also checks the public JWKS and the signing-key list with and without a real session; the Postman runner excludes the Custom Apps folder. The authenticated list must publish the same keys as the JWKS, using standard base64.

```bash
cd backend-core
# Export CORE_DATABASE_URL, CORE_REDIS_URL and CORE_VAULT_MASTER_KEY for your local services.
go run ./cmd/core migrate up
go run ./cmd/core migrate status
go run ./cmd/core migrate down
go run ./cmd/core serve
go run ./cmd/core worker
go run ./cmd/core healthcheck
go test ./cmd/core -count=1
```

Core loads embedded `config.yaml` defaults, an optional `.env` file, and then
process environment variables. Compose supplies `deploy/core/.env` through
`env_file`; `task core:serve` points a host process at that file with `CORE_ENV_FILE`.
Host execution still needs reachable `CORE_DATABASE_URL` and `CORE_REDIS_URL`.

## Conventions

`serve` starts an internal `/metrics` listener on `CORE_METRICS_ADDR` (default `:9464`, explicitly empty disables). `worker` serves `/healthz`, `/readyz` and `/metrics` on `CORE_WORKER_ADDR` (default `:9465`). Neither listener is published to the host by Compose.

Health probes of both processes share a request deadline from `CORE_READINESS_TIMEOUT` (default `1s`, must be positive). `serve` mounts `/healthz` and `/readyz` in their own `LimitRequestDuration` group (`mountHealthRoutes`), outside the API request group, and checks PostgreSQL and Redis within that single budget; `worker` also checks the chat consumer group. A hung dependency yields the shared 503 body (`INTERNAL_ERROR` + `requestId`, rule 4) at the deadline instead of holding the probe. Each process opens a separate deadline-aware Redis probe pool (`newProbeClient`, closed on shutdown); stream readers and job consumers keep their original Redis settings. The session-purge log test uses the shared `syncBuffer` when polling background logs.
See the [shared naming glossary](../../../docs/glossary.md) for terms used across services.

Missing or unknown commands report CLI usage before configuration or dependencies
are initialized. `healthcheck` reads the configured HTTP address and checks
`/healthz` through loopback with its own bounded HTTP client and without opening database clients. `serve` opens and pings Postgres and
Redis before listening and includes both in `/readyz`.

`shutdownTelemetry` stays on `coreRuntime` as the teardown pair for telemetry setup in `newCoreRuntime` and uses the configured timeout. HTTP and telemetry shutdown use `CORE_SHUTDOWN_TIMEOUT` deadlines so unavailable
collectors cannot hold process exit indefinitely. Listening logs use the active
context. An interrupt or termination signal cancels the API or outbox relay work.

`migrate` defaults to `up`; `down` rolls back one migration; failures exit with
code 1. `status` logs version, path and applied/pending state from
`postgres.MigrationStatuses`. Dependency failures (migration, Postgres open, Redis ping) emit one structured error with the catalog code and a sanitized error, never URLs or passwords. The process boundary
recognizes an already logged error and returns a failure exit code without
printing a second copy. Logger creation rejects unknown log levels.
`serveHTTP` passes the injected logger to the Gin engine; `newCoreRuntime` passes `Config.Environment` into the logger; process and HTTP logs follow the shared [log field contract](../../internal/platform/logging/README.md#log-field-contract).

## Common failures

- Missing required environment variables or invalid configuration values fail startup.
- Unreachable Postgres or Redis fails startup or readiness; an occupied HTTP port fails listening.
- Invalid migration SQL or an unknown migration direction makes `migrate` fail and blocks the Compose API/worker startup gate.

All commands that load configuration, including `healthcheck`, require the nonempty
`CORE_VAULT_MASTER_KEY`. Generate a base64 32-byte key with `openssl rand -base64 32`;
keep it stable to preserve access to stored secrets. `CORE_VAULT_KEY_ID` defaults to `v1`.

Core startup configures M0.2 platform-scoped modules. Their data belongs to the [Platform tenant](../../../docs/glossary.md) (`default`). M1 business tenancy must derive `tenant_id` from trusted context, never client or model parameters.

All config-loading commands also require CORE_AUTH_LOGIN_LIMITER_KEY with at least 32 characters; values beginning `change-me` are rejected outside dev. The identity test fixtures supply it explicitly. The serve process periodically purges expired sessions across all tenants through the explicit system-level auth method and refreshes `last_seen_at` during authenticated requests. Expiry decisions use the database clock. Each purge run logs with its own `job_` request id and `duration_ms`.

`serve` validates the vault key and loads the App signing key (`CORE_APP_SIGNING_KEY` or `_FILE`; it refuses to start without one) before dependency access; `ClientContainer.Ragx` is the ragx caller built from it (`ClientContainer.Signer` is the same signer; `initControllerContainer` hands it to `SigningKeyController`, and `initClientContainer` first checks `CORE_APP_PREVIOUS_PUBLIC_KEYS`, so a malformed value stops startup), bootstraps the owner,
then injects the guarded provider catalog into the LLM provider service. The route coverage
test checks every mounted method/path against the shared OpenAPI contract.
The generated Postman collection runs against a live HTTP server backed by
disposable migrated Postgres and Redis in `TestAPI_GeneratedPostmanCollection`.
Its fixtures never change the existing platform roles or read real credentials.

Bootstrap, login and the relay process establish the platform tenant explicitly. The purge job is deliberately system-wide; request repository methods remain scoped. Authenticated business requests use the tenant stored on the session row. Configured trusted proxy networks, keyed login budgets including the IP-only budget, session touch interval, catalog size and breaker cache capacity are injected at startup.

`worker` owns the outbox relay and the session and conversation cleanup schedules. `outbox-relay` remains a deprecated alias. Its health and metrics endpoints use `CORE_WORKER_ADDR`; `healthcheck --target worker` probes it. On shutdown the worker stops accepting work and drains within `CORE_WORKER_DRAIN_TIMEOUT`.


The org's Composio connection routes (`GET`/`PUT`/`DELETE /api/v1/orgs/:orgId/composio`, `POST …/composio/refresh`, `GET …/composio/accounts`; `internal/composio`, M3b 3b.5-2) are mounted by `registerComposioRoutes` behind `RequireOrg`. `container.go` builds the REST client in `newComposioClient` (SSRF guard with `CORE_MCP_PRIVATE_ALLOWLIST`, `outbound.Instrument` with `TargetComposio`, `CORE_COMPOSIO_TIMEOUT`) as `ClientContainer.Composio`, and `ComposioService` from `composiorepository.NewComposioRepo()`, `customapprepository.NewToolRepo()` (source insert), `cfg.Composio.APIKey`, the REST client, `audit.NewWriter()` and `cfg.Composio.MaxToolkits`.
`workerJobs` also registers `mcp-servers.refresh` at `CORE_MCP_REFRESH_INTERVAL` (1h), with the same interval as the sweep deadline and Redis lock lifetime. `worker.go` builds its authenticated, guarded MCP sync separately from chat execution; each server's connect and complete paginated list retain their configured deadlines. Server failures are logged once by the sweep, with successful and failed counts in `mcp servers refreshed`; transport RED metrics and periodic-runner metrics remain enabled.

The MCP OAuth callback (`GET /api/v1/mcp/oauth/callback`, 3b.4-2) is registered in the session group of `routes.go`, outside `RequireOrg`: the tenant comes from the stored OAuth state, not from a path org. `mcp_oauth.go` builds `OAuthService` with the authorization flow (state and token repositories, `OAuthTokenClient`, `CORE_MCP_OAUTH_STATE_TTL`) for both `core serve` and `core worker`; the registry takes it through `WithOAuthTokens` so runs, tests and the refresh sweep send the OAuth bearer.

`composio.go` (M3b 3b.5-3): `newComposioService` builds the Composio service for the API (`POST …/composio/refresh`, settings) and for the worker (`mcpclient.WithComposio` on the run caller factory) with `composioservice.WithSync(customapprepository.NewToolRepo(), composioclient.NewToolLister(clients.MCPDialer), time.Now)`, so the meta tools are listed and called through the shared MCP dialer (guard, same-origin rule, `target="mcp"` metrics).
`mcp_oauth.go` (3b.4-3): `newMCPOAuthService` also wires token refresh: the token client as `Refresher`, `platform/redislock` over the Redis client as `Locker` (lock lifetime `refreshLockBudgets` x `CORE_MCP_TOOL_TIMEOUT`), `CORE_MCP_OAUTH_REFRESH_SKEW`. `newExternalCallerFactory` passes the OAuth service to the run caller as `mcpclient.WithOAuthRenewal`. The Redis client is threaded through `initWorkerRunService`, `newMCPRefreshJob`, `newMCPServices` for this lock.

The operator widget routes (`GET`/`PUT`/`DELETE /api/v1/orgs/:orgId/agents/:agentId/widget`, `POST …/widget/rotate-key`; `internal/widget`, M7 7.2-1) are in `registerOrgRoutes`, behind `RequireOrg`; `container.go` builds `WidgetService` (`newWidgetService`) from `widgetrepository.NewWidgetRepo()`, `agentLookup`, `postgres.NewTransactor(pool)`, `audit.NewWriter()`, `cfg.Widget`, `crypto/rand` and `time.Now`. They work whether or not `CORE_WIDGET_ENABLED` is set; that flag gates only the public listener.
Widget access logs retain the shared HTTP fields and add a server-resolved `widget_id` on every public route. It is empty for requests refused before lookup; no key, token, credential or IP is recorded.

## Provider model cache wiring
`initServiceContainer` builds one `ModelCacheService` from the existing `platform/redisx` client, model repository, typed TTL and pagination batch limit. It injects that service into provider mutations, manual model operations and sync. Cache observations use the runtime metrics registry and request-context logger.

The widget engine also mounts `/widget/loader.js`, `/widget/assets/:file` and
`/widget/v1/frames/:key` behind the same request timeout and HTTP observability.
It constructs `FrameController` with the public service and embedded distribution
only when widgets are enabled. These routes never mount on the main listener.
Docker's Node stage builds widget assets before Go compilation; Compose supplies
named `widget-source` and `widget-contracts` build contexts. Standalone Docker
builds must supply these contexts too (see `deploy/core/README.md`).

## Widget retention worker
When `CORE_WIDGET_ENABLED` is true, `widget-conversations.purge` runs under the periodic Redis lock at `CORE_WIDGET_PURGE_INTERVAL` (24h), with `CORE_WIDGET_PURGE_BATCH` (500) and the conversation purge timeout. It logs conversation and visitor counts; the periodic runner supplies job request ids and RED metrics. The generic conversation purge skips widget conversations.

## Public chat routes (M7 7.4-1)
`registerWidgetListenerRoutes` mounts `POST /public/v1/widgets/{key}/runs/{runId}/stop` with the short authed routes and `POST …/chat` in its own group outside `LimitRequestDuration`, behind `TraceRequests` (+ `TraceAttribute thomas.channel=widget`) and `VisitorAuth`. `PublicChatService` and `PublicChatController` are built only when `CORE_WIDGET_ENABLED`.
