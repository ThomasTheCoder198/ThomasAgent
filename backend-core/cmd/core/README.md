# Core command

## Purpose

Compose core's dependencies and run its API, worker, migrations, health probes and evaluation CLI. Domain behavior belongs in `internal/`; this package owns startup, wiring and shutdown.

## Entry points

- `main.go`, `command.go`: process signals, exit status and `serve|migrate|worker|outbox-relay|healthcheck|eval` dispatch. `outbox-relay` is a deprecated alias for `worker`.
- `runtime.go`, `connections.go`: configuration, logging/telemetry lifecycle and Postgres/Redis clients.
- `container.go`: client, repository, service and controller composition (includes the MCP key registry). Constructors inject dependencies; domain controllers receive services.
- `routes.go`, `server.go`: operator API (including `registerMCPKeyRoutes`), session/CSRF/org middleware, chat SSE and MCP OAuth callback registration. Chat streaming routes have their own deadline/tracing policy.
- `widget_server.go`: the dedicated widget listener, static/frame routes and visitor-only public API/chat; no operator session routes. Enabled by `CORE_WIDGET_ENABLED`.
- `worker.go`: outbox relay, Redis chat consumer and periodic jobs, plus worker health/readiness/metrics.
- `mcp_server.go`: the MCP listener (`mcpEngine`, one `ANY /mcp/v1/agents/:agentId` route via `mcpserver/controller.ServeMCP`, no session/CSRF/`/api/v1`), the MCP services wiring (`newMCPServerServices`) and the worker's tool limiter (`newToolLimiter`: widget's HMAC key, else `CORE_MCP_SERVER_LIMITER_KEY`). Enabled by `CORE_MCP_SERVER_ENABLED`; `mcp_purge.go` is the job `mcp-conversations.purge`.
- `session_purge.go`, `conversation_purge.go`, `approval_sweep.go`, `widget_purge.go`: maintenance job wiring.
- `mcp_oauth.go`: OAuth dependencies, state and token-refresh job wiring.
- `eval.go`, `eval_flags.go`, `eval_deps.go`: `core eval` setup, estimate, run, jev-sweep and export-candidates commands.
- `migrate.go`, `healthcheck.go`, `metrics_server.go`: migration dispatch and operational listeners/probes.

## Dependencies

- Uses: domain layer packages, platform config/logging/telemetry, Postgres, Redis, outbound clients and embedded migrations.
- Used by: Compose `core`, `core-worker` and `migrate`; local `task core:serve` and `task core:eval`.

## Run & test

From the repository root:

```bash
task core:serve
task core:eval -- estimate --help
```

From `backend-core/`, with reachable database/Redis and required secrets:

```bash
go run ./cmd/core migrate status
go run ./cmd/core worker
go run ./cmd/core healthcheck --target worker
go vet ./cmd/core
go test ./cmd/core -count=1
```

Tests that wire storage require Docker; HTTP/domain integration tests live in `tests/integration/`. Build widget assets with `task widget:build` before a local Go build that must serve the widget.

## Conventions

Embedded `internal/platform/config/config.yaml` defaults are overridden by dotenv and then process environment. `CORE_ENV_FILE` selects dotenv; `task core:serve` uses `deploy/core/.env`. Host runs still need host-reachable `CORE_DATABASE_URL` and `CORE_REDIS_URL`, stable vault/limiter secrets and the App signing key for serving.

`serve` exposes internal metrics on `CORE_METRICS_ADDR`; `worker` serves health, readiness and metrics on `CORE_WORKER_ADDR`. Compose does not publish these internal listeners. The widget listener has its own `CORE_WIDGET_LISTEN_ADDR` and the MCP listener `CORE_MCP_SERVER_LISTEN_ADDR` (`serveListeners` runs the main listener plus every extra one that is on). Chat spans use the non-global tracing provider; other boundaries use structured logs and RED metrics.

## Common failures

- Missing/invalid vault, limiter or App signing key: correct deployment secrets before opening dependencies.
- Host database/Redis connection refused: override container-topology URLs for local execution.
- Widget routes return 503: generate the widget assets before compiling core.
- Listener bind failure: free the configured address; a failed public/widget/MCP listener shuts down its peers.


## Organization deletion

organization_delete.go wires the thomas.organization.delete.requested consumer beside the relay, periodic jobs and chat consumer. It uses configured stream delivery limits, existing retry policy, RED metrics, signing keys and ragx API client; the API injects the run stopper for immediate cancellation.


## Organization restore window (2026-11-14)

The worker registers organization.retention.purge with typed interval/timeout/batch bounds and its existing periodic request-id/RED instrumentation; the API injects restore retention and reports it in organization DTOs.

## Attachments (M5 5.2)

`routes.go` mounts the attachment routes (`registerAttachmentRoutes`); the API container builds `AttachmentService` and hands the chat service an `AttachmentResolver` as its `Attachments` gate. The worker builds the same resolver for the prompt, passes `ragx.Caller` as `AttachmentTools`, and registers the periodic job `attachments.purge` (`attachment_purge.go`, `CORE_ATTACHMENT_PURGE_*`), which `workerJobs` takes as its third argument.

## Org members (RBAC B2 / B8 / F3)

`routes.go` mounts `/api/v1/orgs/:orgId/members…` on the org-scoped group (`registerMemberRoutes`); `container.go` builds `MemberService` (`addOrgServices`) with `config.Mail` and `config.Members`. `runtime.go` validates `CORE_MAIL_PROVIDER` at startup via `mailer.ValidateProvider`. `invite_email.go` wires `members.invite-email` using `mailer.New(cfg.Mail)`, `mailer.NewRedisSentMarker`, `mailer.NewDeliveryHandler`, and `memberservice.NewInviteEmailSource` when `Mail.Enabled()` is true.

Member Google sign-in (RBAC B7): `google_login.go` builds `authservice.WithGoogleLogin` from the shared Google config and `newAuthController`; `routes.go` mounts `GET /api/v1/auth/providers`, `/auth/google/start` and `/auth/google/callback` on the public `api` group (the providers route is in the label test's allowlist; the Google routes are covered by its `/api/v1/auth/google/` prefix).
