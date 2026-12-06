# Config

## Purpose
Loads typed startup configuration from CORE_ environment variables and validates required values and retry policy.

## Entry points
- `BreakerConfig` supplies typed provider circuit breaker settings.
- `Load() (Config, error)` — called during core startup.
- `Config`, `HTTPConfig`, `MetricsConfig`, `RetryConfig`, `ConsumerConfig`, `OutboxRelayConfig` — configuration consumed by platform services. `Config.OutboxRelay` retains the `CORE_RELAY_` environment prefix and its existing defaults.

## Dependencies
- Uses: `github.com/caarlos0/env/v11`, platform logging's `ParseLevel`, and Go standard library.
- Used by: core startup and platform adapters added in subsequent tasks.

## Run & test
```bash
cd backend-core
go test ./internal/platform/config/... -count=1
```

## Conventions
`CORE_READINESS_TIMEOUT` defaults to `1s` and must be positive. It bounds the worker's health probe request, including all readiness dependency checks.

See the [shared naming glossary](../../../../docs/glossary.md) for terms used across services.
`Load` reads embedded `config.yaml` as the single source of non-secret defaults. It then reads `.env` in the process working directory when present (or `CORE_ENV_FILE` when set), and finally applies process environment variables. Precedence: process environment > dotenv > config.yaml. An explicitly named missing dotenv file is an error. Compose injects `deploy/core/.env` through `env_file`; `task core:serve` names that file for a host process. Core keeps values in a per-load map and does not mutate process environment.

`CORE_DATABASE_URL`, `CORE_REDIS_URL`, `CORE_AUTH_LOGIN_LIMITER_KEY`, and `CORE_VAULT_MASTER_KEY` are required. Compose builds database/Redis URLs from the Postgres service values. An empty `CORE_METRICS_ADDR` disables the listener; an empty `CORE_LOGS_OTLP_ENDPOINT` disables remote log export. All other empty overrides retain a nonempty YAML default.

`Load` returns startup errors without logging. Retry maximum delay must be at least the base delay; retry attempts, stream deliveries, breaker failure threshold and half-open call limit must be at least one.

Metric buckets must be nonempty, finite, positive and strictly ascending. The metrics constructor receives the configured slices directly, keeping config independent of the Prometheus registry.

`AppConfig` (`CORE_APP_*`) configures the App token core signs for ragx: key id, issuer, audience and TTL, with defaults in `config.yaml`. The TTL must be a whole number of seconds from `MinAppTokenTTL` (1 s) to `MaxAppTokenTTL` (60 s, spec §3.1); the signer writes `exp` in whole seconds, so a fraction would be truncated. The signing key is `CORE_APP_SIGNING_KEY` (PKCS#8 PEM value) or `CORE_APP_SIGNING_KEY_FILE` (a mounted file), never both. It is not required here: `apptoken.LoadSigningKey` checks it when `serve` starts, so `migrate` and `outbox-relay` run without it. Two keys serve the public JWKS (M3a): `PREVIOUS_PUBLIC_KEYS` (default empty; `kid=base64std,kid=base64std`, the public keys of earlier signing keys kept for a rotation) is parsed by `apptoken.ParsePreviousPublicKeys` at startup, not here (`apptoken` imports `config`); `JWKS_MAX_AGE` (300s, a whole number of seconds >= 1s) is the route's `Cache-Control` max-age.

`RagxConfig` (`CORE_RAGX_*`) configures `internal/platform/ragx`: the base URL, the connect, request (typed calls) and response-header timeouts, `IDLE_CONN_TIMEOUT` (60s, > 0; keep it below ragx's keep-alive), the cap on a ragx error body (`MAX_ERROR_BODY_BYTES`), the cap on a forwarded response (`MAX_RESPONSE_BYTES`) `PROVISION_ATTEMPTS` and `TOOL_TIMEOUT` (25s, > 0; bounds one agent tool call unless the manifest gives the tool its own `timeoutMs`; ragx's own deadline is shorter) and `MANIFEST_TTL` (5m, > 0; how long core keeps ragx's App manifest, the source of the KB tool definitions, before it fetches it again). The forward uses the HTTP route's deadline. Budget rule: `PROVISION_ATTEMPTS × REQUEST_TIMEOUT + (attempts − 1) × CORE_RETRY_MAX_DELAY` must stay below `CORE_HTTP_REQUEST_TIMEOUT`, or startup fails. Defaults are in `config.yaml`. Ruling F22 (no `IdleConnTimeout`) was reversed by the owner on 2026-10-14 after R-EOF.

`CustomAppConfig` (`CORE_CUSTOM_APP_*`, M3a) bounds Custom Apps. The prefix is `CUSTOM_APP_` because `CORE_APP_*` already means the App token. The registry uses `MANIFEST_MAX_BYTES` (262144, >= 1), `MAX_TIMEOUT` (30s: > 0 and never above `MaxCustomAppTimeout`, the contract's ceiling for a tool's `timeoutMs`) and `PRIVATE_ALLOWLIST` (comma-separated exact `host:port`, checked with `outbound.ValidatePrivateAllowlist`; empty by default, the dev `.env` adds the sample app). The App client (`internal/customapp/client`, wired in `cmd/core`) uses `CONNECT_TIMEOUT` (5s, the dial only), `MAX_RESPONSE_BYTES` (1 MiB), `MAX_ERROR_BODY_BYTES` (64 KiB), `TOOL_MAX_ATTEMPTS` (3, >= 1), `RETRY_BASE_DELAY` (200ms, > 0 and <= `RETRY_MAX_DELAY`, 2s); the tool-call list of 3a.1-5 uses `TOOL_CALLS_PAGE_LIMIT` (50) and `TOOL_CALLS_PAGE_MAX` (200, not below the limit). Defaults are in `config.yaml`.

`ChatConfig.MaxTools` (`CORE_CHAT_MAX_TOOLS`, 40, >= 1) is the most tools one Agent offers its model: the KB tools plus the active, non-off tools of the Apps enabled for it (M3a R17). `AppService.SetAgentSources` refuses a set above it with `TOO_MANY_TOOLS`; the toolset builder (3a.3-1) truncates to it.

`ApprovalConfig` (`CORE_TOOL_APPROVAL_*`, M3a R4) bounds tool approvals: `TTL` (30m, > 0) is how long a parked `ask` call waits for the owner (the run reads it as `RunDeps.ApprovalTTL`); `SWEEP_INTERVAL` (1m) and `SWEEP_TIMEOUT` (30s), both > 0, belong to the expiry sweep job of 3a.3-5.

`MCPConfig` (`CORE_MCP_*`, M3b R7/R11, `mcp_config.go`) bounds the MCP client platform: `CONNECT_TIMEOUT` (5s), `TOOL_TIMEOUT` (30s; > 0 and never above `CORE_CHAT_RUN_DEADLINE`), `MAX_RESPONSE_BYTES` (1 MiB), `PRIVATE_ALLOWLIST` (exact `host:port`, empty by default; the dev `.env` names `sample-mcp:8200` and `fake-composio:8300`), `REFRESH_INTERVAL` (1h), `LIST_MAX_PAGES` (20), `OAUTH_STATE_TTL` (10m), `OAUTH_REFRESH_SKEW` (60s), all > 0 / >= 1, and `OAUTH_REDIRECT_URL` (empty, or the public callback URL). `ComposioConfig` (`CORE_COMPOSIO_*`) holds `BASE_URL` (`https://backend.composio.dev`), `MCP_ORIGINS`, `CONNECT_HOSTS` (bare host names), `CONNECT_LINK_TTL` (10m), `TIMEOUT` (15s), `MAX_TOOLKITS` (50; a list cap only, enabling a toolkit adds no tools to a run), `CATALOG_TTL` (10m) and `CATALOG_CACHE_ENTRIES` (200) for the in-process toolkit catalog cache, and `CALLBACK_URL` (absolute http(s) page of the web app Composio returns the user to after authorizing; no query or fragment; default `http://localhost:3000/tools/composio/connected`, set it to the public web origin in production). Every URL here must be an absolute `https` URL (origins without a path); plain `http` is accepted only for a host:port on `CORE_MCP_PRIVATE_ALLOWLIST`. `AuditRetentionConfig` (`CORE_AUDIT_*`) sets the purge of `tool.call` audit rows: `TOOL_CALL_RETENTION` (2160h), `RETENTION_INTERVAL` (24h), `RETENTION_BATCH` (1000). Defaults are in `config.yaml`; the consumers land in M3b tasks 3b.1-3 and later.

`WidgetConfig` (`CORE_WIDGET_*`, M7 R3/R6/R8/R18, `widget_config.go`) bounds the public widget. `ENABLED` is false by default and gates the secret and origin checks (and, in later tasks, the second listener and the purge job), so a stack without widget secrets starts as before. When enabled, `TOKEN_KEY` and `LIMITER_KEY` (`.env`) must each be at least 32 characters and `PUBLIC_ORIGIN` an absolute `http(s)` origin without path or query; an error names the key and never the value. Always checked: `LISTEN_ADDR` (`:8085`), `TOKEN_ISSUER`, `TOKEN_TTL` (15m), `DEV_HTTP_HOSTS` (`localhost,127.0.0.1`), `MAX_ORIGINS` (20), the rate limits `SESSION_PER_IP_PER_MINUTE` (10), `MESSAGES_PER_VISITOR_PER_MINUTE` (6), `MESSAGES_PER_VISITOR_PER_DAY` (200), `MESSAGES_PER_IP_PER_MINUTE` (30), `TOOL_CALLS_PER_VISITOR_PER_HOUR` (20), `SNIPPET_MAX_RUNES` (400), `RETENTION_DEFAULT` (2160h), `PURGE_INTERVAL` (24h), `PURGE_BATCH` (500) and `MAX_GREETING_RUNES` (280), all > 0.

`MCPServerConfig` (`CORE_MCP_SERVER_*`, Agent MCP server, `mcp_server_config.go`) bounds the per-Agent MCP endpoint. `ENABLED` is false by default and gates the secret and origin checks, the third listener and the purge job. When enabled, `LIMITER_KEY` (`.env`) must be at least 32 characters, `PUBLIC_ORIGIN` an absolute `http(s)` origin without path or query and `LISTEN_ADDR` non-empty; an error names the key and never the value. Always checked, all > 0: `CALLS_PER_KEY_PER_MINUTE` (30), `MAX_CONCURRENT_PER_KEY` (4), `TOOL_CALLS_PER_KEY_PER_HOUR` (60), `AUTH_FAILURES_PER_IP_PER_MINUTE` (20), `PROGRESS_INTERVAL` (10s), `LAST_USED_RESOLUTION` (1m), `RETENTION` (360h, conversation retention for channel `mcp`), `PURGE_INTERVAL` (24h), `PURGE_BATCH` (500), `KEY_NAME_MAX_RUNES` (80) and `MAX_KEYS_PER_AGENT` (50). Defaults: `LISTEN_ADDR` `:8086`, `PUBLIC_ORIGIN` `http://localhost:8086`.

`PaginationConfig` (`CORE_PAGINATION_*`) is the page bound of every list without limits of its own: `DEFAULT_LIMIT` (100) must be >= 1 and not above `MAX_LIMIT` (200); see `platform/pagination`.

`ConversationConfig` (`CORE_CONVERSATION_*`) bounds the conversation and eval-candidate list pages: `PAGE_DEFAULT_LIMIT` (30) must be >= 1 and not above `PAGE_MAX_LIMIT` (100).
It also sets inactive conversation retention (720h), purge interval (1h), and batch size (500). All three must be positive.

`WorkerConfig.ChatConcurrency` (`CORE_WORKER_CHAT_CONCURRENCY`, 8) is how many chat runs one worker executes at once. `ChatConfig` (`CORE_CHAT_*`) tunes the chat run in the worker (amendment W): `RUN_DEADLINE` (5m) and `FINISH_TIMEOUT` (10s) bound a run and its partial save; `HOUSEKEEPING_TIMEOUT` (30s, > 0) bounds each compaction summary page and title call, which is skipped on timeout; `JOB_VISIBILITY_TIMEOUT` (5m40s) must be greater than their sum, or startup fails; `RUN_LEASE` (30s) and `RUN_HEARTBEAT_TIMEOUT` (5s, must be shorter than a third of the lease, because the heartbeat beats three times per lease); `RUN_STREAM_MAX_EVENTS` (20000), `RUN_STREAM_MAX_BYTES` (8388608) and `RUN_STREAM_GRACE` (2m) bound and expire a run stream; `RELAY_STATUS_CHECK` (5s) is how often the SSE relay consults the run row. The same struct holds the run loop's tunables: `MAX_STEPS` (20), `HISTORY_TURNS` (20), `MAX_PARALLEL_TOOLS` (4), `MAX_TOOL_CALLS_PER_STEP` (8), `MAX_OUTPUT_TOKENS` (4096), `TOOL_OUTPUT_MAX_CHARS` (32000), `MESSAGE_MAX_RUNES` (8000), `DEFAULT_CONTEXT_WINDOW` (128000), `FOLLOWUP_REWRITE_ENABLED` (false; the M6 6.2-2 follow-up question rewrite on `chat.fast`) with `FOLLOWUP_MAX_OUTPUT_TOKENS` (128, >= 1), `CITATION_REGENERATE_ENABLED` (false; the M6 6.2-3 regenerate-on-flag measure) and `CITATION_REGENERATE_MAX` (1, >= 1; regenerations per run), `ROUTER_THRESHOLD_SMALLTALK` and `ROUTER_THRESHOLD_OUT_OF_SCOPE` (0 = unset, so the global `ROUTER_THRESHOLD` applies; each in [0, 1]; `ChatConfig.RouterThresholdFor(route)` picks the value), and the compaction, router, citation-check, steer and title settings that 2b-6 to 2b-8 consume (each key and default is in `config.yaml`; counts and sizes must be >= 1, ratios in range).

`TracesConfig` (`CORE_TRACES_*`, plan M2b B2-4) is the chat route's trace export: `OTLP_ENDPOINT` (empty = off) must be a full http(s) URL with the signal path (the same rule as `CORE_LOGS_OTLP_ENDPOINT`), `API_KEY` (secret, `.env` only, printable ASCII without spaces) becomes a bearer header, and `PROJECT` (`thomas-core`, must not be empty) is the Phoenix project.

`BudgetConfig` (`CORE_BUDGET_*`, plan M4.1) seeds the cost caps until the operator saves limits in Settings: `DAILY_USD` (5) and `RUN_USD` (0.5) must be > 0 and not above `MAX_USD` (1000), which also bounds every later cap or override. `ORG_DAILY_USD` and `ORG_RUN_USD` (both 0, M6 6.2-5) seed every org that has not saved its own caps: 0 means "no org cap" (only the platform caps apply), a set value must be <= `MAX_USD`, and the seed stops applying once an org saves limits. `UsageConfig` (`CORE_USAGE_*`) bounds the Usage API range: `MAX_RANGE_DAYS` (92) and `DEFAULT_RANGE_DAYS` (30), both >= 1 with the default not above the maximum. `JobsConfig` (`CORE_JOBS_*`, plan M4.2) holds `DEAD_LETTER_PAGE_LIMIT` (100, >= 1): the most dead letters the Jobs API lists per source (core's `chat.runs` and each ragx stream), and `DEAD_LETTER_SCAN_LIMIT` (2000, >= the page limit): the maximum core DLQ entries read per source request across all tenants. Older entries outside this scan window are not listed. `CORE_PHOENIX_URL` (default empty, plan M4.2) is the browser-facing Phoenix base the Run Inspector appends `/redirects/traces/{traceId}` to; empty means no trace links, and a set value must be an `http(s)` URL without credentials, query or fragment (trailing slashes are ignored).

Log levels are validated through `logging.ParseLevel`, the same parser used to construct loggers; unknown names fail startup.

The logger's field contract is defined in the [logging README](../logging/README.md#log-field-contract). `Config.Environment` supplies every logger's deployment environment.

`CORE_RELAY_STREAM_MAX_LEN` (default 10000, config.yaml; env overrides) caps the acknowledged entries each outbox stream keeps.

## Common failures
- Missing or empty vault master key ? generate with `openssl rand -base64 32` and set CORE_VAULT_MASTER_KEY. Format is checked when constructing the vault cipher.
- Missing or empty database/Redis URL → set both required variables.
- Invalid duration or integer → use Go duration syntax or an integer.
- `CORE_APP_TOKEN_TTL` below 1s, above 60s or not a whole number of seconds, or both signing key variables set → startup fails; fix the value.
- `CORE_RAGX_URL` not an absolute http(s) URL, or a non-positive `CORE_RAGX_*` timeout, byte limit or attempt count, or a provisioning budget at or above the HTTP request timeout → startup fails; fix the value.
- Unknown log level → choose debug, info, warn, or error.
- Retry maximum delay below base delay → increase CORE_RETRY_MAX_DELAY.

Config has no tables; it configures M0.2 platform-scoped modules. Their data belongs to the [Platform tenant](../../../../docs/glossary.md) (`default`). M1 business tenancy must derive `tenant_id` from trusted context, never client or model parameters.

Auth configuration uses CORE_AUTH_OWNER_EMAIL and CORE_AUTH_OWNER_PASSWORD for bootstrap, CORE_AUTH_SESSION_TTL (720h), CORE_AUTH_SESSION_PURGE_INTERVAL (1h), CORE_AUTH_COOKIE_SECURE (false), CORE_AUTH_LOGIN_MAX_ATTEMPTS (10), CORE_AUTH_LOGIN_WINDOW (15m), CORE_AUTH_MIN_PASSWORD_LENGTH (12), and CORE_AUTH_TRUSTED_PROXY_HEADER (empty by default) and CORE_AUTH_TRUSTED_PROXY_CIDRS (empty by default). Argon2id uses CORE_AUTH_PASSWORD_HASH_ITERATIONS (2, minimum 2), CORE_AUTH_PASSWORD_HASH_MEMORY_KIB (exactly 65536), CORE_AUTH_PASSWORD_HASH_PARALLELISM (1), CORE_AUTH_PASSWORD_HASH_SALT_LENGTH (16, minimum 8), CORE_AUTH_PASSWORD_HASH_KEY_LENGTH (32, minimum 16), and CORE_AUTH_PASSWORD_HASH_MAX_CONCURRENCY (4). CORE_AUTH_LOGIN_LIMITER_KEY is the HMAC key for login-limiter identities: at least `MinimumSecretLength` (32) characters and no `change-me` outside dev. Rotating it resets the email budgets. CORE_SERVICE_TOKEN was removed (ruling R-ST); a stale value in `.env` is ignored. Bootstrap credential validation belongs to the auth service when no owner exists.

Auth session TTL and login window must be positive durations; minimum password length and maximum login attempts must be at least one. These startup checks do not require optional owner bootstrap credentials when loading config; EnsureOwner validates credentials when no owner exists.

Provider configuration validates timeout, response-byte cap and breaker limits before startup. The runtime response-byte default lives in `config.yaml`; `DefaultProviderMaxResponseBytes` remains for the programmatic compatibility catalog constructor. Private destination exceptions default to empty; they authorize HTTP and private/loopback connectivity only for exact hostname:port matches. See the [outbound module](../outbound/README.md) for URL, DNS and redirect policy. Allowlist validation never echoes malformed input.

The account-wide login limit uses CORE_AUTH_LOGIN_EMAIL_MAX_ATTEMPTS independently of the email/IP limit. CORE_AUTH_LOGIN_IP_MAX_ATTEMPTS is a separate IP-only budget across emails and must be at least one. Trusted proxy CIDRs must parse successfully. CORE_AUTH_SESSION_TOUCH_INTERVAL controls last_seen_at write frequency. Provider synchronization and breaker cache size are bounded by CORE_PROVIDER_MAX_REMOTE_MODELS and CORE_PROVIDER_MAX_BREAKERS; both must be positive. CORE_PROVIDER_BREAKER_* is the only breaker configuration namespace; unused CORE_BREAKER_* settings are no longer read. Deployment and example validation are covered by deploy_test.go.

The worker listener and drain use `CORE_WORKER_ADDR` and `CORE_WORKER_DRAIN_TIMEOUT`. Periodic cleanup deadlines use `CORE_SESSION_PURGE_TIMEOUT`, `CORE_CONVERSATION_RETENTION_PURGE_TIMEOUT`, and `CORE_AUDIT_RETENTION_TIMEOUT`. Defaults live in `config.yaml`.

`AuditRetentionConfig.RetentionTimeout` (`CORE_AUDIT_RETENTION_TIMEOUT`, 10m) must be positive. It independently bounds the `audit.tool-calls.purge` run and Redis lock, so conversation cleanup tuning cannot change the audit purge deadline.

`EvalConfig` (`CORE_EVAL_*`, M6 6.1-5) bounds `core eval`: `MAX_RUN_USD` (2.00) and `MAX_SETUP_USD` (4.50, the core share of the combined 5.50; ragx keeps 1.00) must be > 0 and not above `CORE_BUDGET_MAX_USD`; `JUDGE_INPUT_TOKENS` (1500) and `JUDGE_OUTPUT_TOKENS` (60) are >= 1 (estimator inputs, and the output cap of a judge call); `INGEST_USD_PER_PAGE` (0.005, Datalab balanced $4 per 1000 pages plus an embedding margin) is >= 0; `CANDIDATE_MAX_RUNES` (8000) is >= 1 (every text field of an Inspector eval candidate is trimmed to it, 6.1-7); `CONCURRENCY` (4, 6.1-9) is how many items the runner scores at once and must be >= 1 and <= `CORE_WORKER_CHAT_CONCURRENCY` (use one value for every M6 run); `ITEM_RETRIES` (2, >= 0), `ITEM_RETRY_BASE_DELAY` (5s, > 0) and `ITEM_RETRY_MAX_DELAY` (60s, >= base) bound the retries of an item whose chat ended in a retryable provider code; `BASE_URL` (`http://localhost:8080`) is the running core API the runner drives. `JUDGE_MODEL_ID` is **not** validated here, so `serve` and `worker` start without it: only the eval subcommands refuse an empty, malformed, unknown, decision or role-under-test judge. `EMAIL` and `PASSWORD` are the eval user's login: environment only, never in `config.yaml`, never logged.

## Platform Composio credential

The platform key replaces per-org vault credentials (FB-4b). Configuration and migration behavior: [Composio service](../../composio/service/README.md#platform-composio-credential-2026-11-05).

## Selectable model cache
`CORE_LLM_MODEL_CACHE_TTL` (`LLM.ModelCacheTTL`) defaults to `1h` in the embedded `config.yaml`. Environment/dotenv precedence is unchanged; values below `1ms` are rejected because Redis uses millisecond expirations. Both versioned snapshot and current pointer use this TTL. Core reuses `CORE_PAGINATION_MAX_LIMIT` for DB refill batch size. No deployment tuning default is duplicated in `.env.example` or Compose.


CORE_WIDGET_CONVERSATIONS_LIST_LIMIT defaults to 20 and must be positive. It sets both the default and maximum public conversation list page size.


## Organization deletion

OrganizationDelete.BatchSize (CORE_ORG_DELETE_BATCH_SIZE, default 500, positive) bounds tenant SQL cleanup batches; the default lives only in config.yaml.


## Organization restore window (2026-11-14)

Organization deletion uses CORE_ORG_DELETE_RETENTION (720h), INTERVAL (1m), TIMEOUT (30s), and BATCH_SIZE (500) from typed config.yaml; each is positive and environment overrides are supported.

## Attachments (M5 5.2)

`AttachmentConfig` (`CORE_ATTACHMENT_*`, defaults in `config.yaml`): `MAX_PER_MESSAGE` 20, `MAX_PER_CONVERSATION` 100, `MAX_FILE_BYTES` 104857600 (mirrored in `contracts/chat-attachment.json`; `TestAttachmentDefaults_MatchTheSharedContract` is the drift test), `RETENTION` 720h, `PURGE_INTERVAL` 1h, `PURGE_BATCH` 500, `PURGE_TIMEOUT` 5m, `ORPHAN_GRACE` 24h, `LIST_FETCH_CONCURRENCY` 8 (parallel ragx status reads of one list call).

`GoogleConfig` (`CORE_GOOGLE_*`, M5 5.4): `CLIENT_ID` and `CLIENT_SECRET` (`.env` only; both or neither; unset = Google off, routes answer `GOOGLE_NOT_CONNECTED`, the sync job is not registered), `REDIRECT_URL` (default `http://localhost:3000/api/v1/google/oauth/callback`, the web origin), `CONNECTED_URL` (default `http://localhost:3000/google/connected`), `PICKER_API_KEY` and `APP_ID` (public, for the Picker), `OAUTH_STATE_TTL` 10m, `REFRESH_SKEW` 60s, `SYNC_INTERVAL` 1h, `SYNC_BATCH` 100, `SYNC_TIMEOUT` 10m, `IMPORT_TIMEOUT` 2m (also the per-org import lock TTL), `HTTP_TIMEOUT` 30s.

`MailConfig` (`CORE_MAIL_PROVIDER` default `smtp`, and `CORE_SMTP_*`, RBAC B2/F3): `PROVIDER` selects the mailer implementation in `internal/platform/mailer`; `HOST` and `FROM` (both or neither; `Enabled()` is true when both are set, otherwise invites are stored with `email_status=not_configured` and nothing is enqueued), `PORT` 587, `USERNAME`, `PASSWORD` (`.env` only, never in config.yaml), `TIMEOUT` 15s. The mailer and the mail delivery pipeline reuse this section. `MembersConfig` (`CORE_MEMBERS_INVITE_TTL`, default 336h = 14 days) is how long an invitation stays valid. `CORE_PUBLIC_WEB_URL` (default `http://localhost:3000`) is the web origin the invite email links to (`/login`).

Attachment previews: `GET /api/v1/orgs/{orgId}/conversations/{conversationId}/attachments/{attachmentId}/image` returns bounded PNG/JPEG bytes with the stored media type, inline disposition and nosniff. `GET` on the sibling `/content` returns `{mode, markdown, pageCount, truncated}` in the shared envelope; indexed null markdown passes through. Both enforce conversation ownership before ragx, refuse expired/deleted files (404), and require ready status (409 otherwise). Non-image byte requests return catalog `ATTACHMENT_FAILED` (422). Both use `Cache-Control: private, max-age=<CORE_ATTACHMENT_IMAGE_CACHE_MAX_AGE>` (seconds, default 300); content truncates at the last newline within `CORE_ATTACHMENT_PREVIEW_MAX_BYTES` (default 2097152), falling back to a UTF-8 boundary for a single long line. Image reads reuse `CORE_ATTACHMENT_IMAGE_MAX_BYTES`. Metrics add fixed `image` and `content` route labels; existing HTTP middleware and ragx caller log request_id and duration_ms without bytes.

Google sign-in (RBAC B7): `CORE_GOOGLE_LOGIN_REDIRECT_URL` (`GoogleConfig.LoginRedirectURL`, absolute URL on the web origin, default `http://localhost:3000/api/v1/auth/google/callback`; register it with Google next to the Drive redirect URI) and `CORE_AUTH_GOOGLE_STATE_TTL` (`AuthConfig.GoogleStateTTL`, 10m, positive). Member sign-in is on when `GoogleConfig.LoginEnabled()` is true: the shared client id and secret plus a login redirect URL. Secrets stay in `.env`.
