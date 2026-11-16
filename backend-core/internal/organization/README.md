# Organization

## Purpose

Owns the organizations the operator manages and provisions each one into ragx synchronously. It does not own Knowledge Bases or the app proxy: those use `RequireOrg` from here to learn which org a request is for.

## Entry points

The domain follows the same layers as every core domain: `controller → service → repository` (and a ragx call through `platform/ragx`), with `model`, `dto` and `middleware` beside them.

| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only | `OrganizationController.HandleCreateOrganization` |
| `dto/` | JSON request and response types | `CreateOrganizationRequest`, `OrganizationResponse` |
| `service/` | Rules, transactions and the ragx sync | `OrganizationService`, `RagxProvisioner` |
| `repository/` | SQL only | `OrganizationRepo` |
| `model/` | Domain types and the name rule | `Organization`, `Settings`, `NormalizeName` |
| `middleware/` | `RequireOrg` | `RequireOrg`, `OrganizationFromContext` |

Routes: `GET`/`POST /api/v1/orgs`, `GET`/`PATCH /api/v1/orgs/{orgId}`, `POST /api/v1/orgs/{orgId}/provision`.

## Dependencies

- Uses: `platform/ragx` (`Caller.ProvisionOrg`), `platform/retry`, `platform/audit`, `platform/postgres`, `platform/tenant`, `platform/httpx`, named catalog errors.
- Used by: `cmd/core` (routes and the composition root); the app proxy (`internal/appproxy`) through `RequireOrg`.

## Run & test

```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/organization/... ./tests/integration -count=1 -p 1
```

The HTTP flow with a fake ragx that verifies the App token lives in `tests/integration/organization_http_test.go`.

## Conventions

- Organizations are platform data: rows carry `tenant_id = 'default'`. The id is a core-generated UUID and is never `default` (a CHECK enforces it). The id is the tenant id of the org's business data and ragx's `org_id`.
- Provisioning is synchronous: there is no outbox job and no worker. Create inserts `pending`, commits, then calls ragx; a ragx error becomes the org's state (`failed` + `ragxErrorCode`), not the call's error, so create always answers 201 and `POST /provision` always answers 200 with the real state (ruling P1).
- `PATCH` of a non-`ready` org only writes the row; Retry (`POST /provision`) sends the current values (P2). `PATCH` of a `ready` org syncs at once; a failed sync keeps it `ready` with `settingsSynced = false` and the code.
- The row starts at `settings_version = 1` and increments on each real name or parsing change. Core sends that version with each ragx PUT. It marks `settingsSynced` true only when ragx returns the row's current version; a late result for an older version cannot claim the newer edit. An unchanged PATCH writes nothing. A successful PUT still marks the org `ready`.
- Provisioning runs on a context detached from the request's cancellation, bounded per attempt by `CORE_RAGX_REQUEST_TIMEOUT`, so a closed browser tab still records the outcome (P4). Attempts: `CORE_RAGX_PROVISION_ATTEMPTS`; only retryable errors are retried.
- `RequireOrg` is the only place a path org becomes tenant context (AGENTS.md rule 11).
- The name limit (200 characters) is repeated in Go, OpenAPI, ragx and the frontend; each side has a test that pins it.

## Common failures

- `failed` with `LLM_ROLE_NOT_ASSIGNED` → ragx has no embedding role → assign it in the ragx UI, then Retry.
- `failed` with `RAGX_UNAVAILABLE` → ragx unreachable or misconfigured (a rejected App token also maps here) → check `CORE_RAGX_URL` and the signing key, then Retry.
- `pending` for long → the process died between commit and the ragx call → Retry.


## Asynchronous organization deletion and retention

DELETE `/api/v1/orgs/{orgId}?confirmName=<exact current name>` is platform-only and returns 202 with `deletedAt` and `purgeAfter`. Its transaction cancels active runs/approvals and records the platform audit; it calls no ragx API, enqueues no purge and removes no data. Active lists exclude soft-deleted organizations; `GET /api/v1/orgs?deleted=true` uses the same cursor/name search for deleted and purging rows. `ORG_DELETING` (409) fences org-scoped routes and provisioning. Widget lookup and scheduled refresh/retention skip deleted orgs, and the database fence rejects late INSERT/UPDATE/DELETE operations during the restore window.

`POST /api/v1/orgs/{orgId}/restore` clears the dates under a row lock without reprovisioning. Active names are unique through a partial index; reuse is allowed, and restore returns 409 `ORG_NAME_TAKEN` when occupied. Once `purgeStartedAt` exists, restore returns 409 `ORG_RESTORE_CONFLICT`; after completion it returns 404. Repeat restore on an active org and repeat soft DELETE are idempotent.

Typed configuration: `CORE_ORG_DELETE_RETENTION=720h`, `CORE_ORG_DELETE_INTERVAL=1m`, `CORE_ORG_DELETE_TIMEOUT=30s`, `CORE_ORG_DELETE_BATCH_SIZE=500`, all in config.yaml. The periodic job `organization.retention.purge` selects due rows with `FOR UPDATE SKIP LOCKED`; its row lock serializes with restore. It snapshots billing, sets the purge-start marker and `ragxStatus=deleting`, and enqueues the existing `thomas.organization.delete.requested` job in the same transaction. Existing job instrumentation supplies request IDs, duration and RED metrics. The purge worker keeps its signed ragx DELETE, external cleanup and committed SQL batches; failed purges can still be retriggered with DELETE, and duplicate jobs serialize. No purge-now endpoint is exposed.

The policies below apply only after purge starts.

The table policy is applied to all rows whose tenant_id is the deleted org. Platform-owned rows with tenant_id=default remain unless specified. PostgreSQL catalog discovery covers every tenant_id table, including future additions; integration tests query every such table and assert zero rows for the deleted tenant.

| Table | Deleted tenant policy | Platform retention |
|---|---|---|
| `agent_tool_sources` | Hard delete in committed batches | Retain default tenant rows |
| `agents` | Hard delete in committed batches | Retain default tenant rows |
| `app_versions` | Hard delete in committed batches | Retain default tenant rows |
| `approvals` | Hard delete in committed batches | Retain default tenant rows |
| `apps` | Hard delete in committed batches | Retain default tenant rows |
| `audit_events` | Hard delete in committed batches | Keep platform lifecycle audit with actor, org id/name; delete tenant tool/user content |
| `budget_limits` | Hard delete in committed batches | Retain default tenant rows |
| `budget_overrides` | Hard delete in committed batches | Retain default tenant rows |
| `composio_connections` | Hard delete in committed batches | Retain default tenant rows |
| `conversations` | Hard delete in committed batches | Retain default tenant rows |
| `eval_candidates` | Hard delete in committed batches | Retain default tenant rows |
| `llm_usage` | Move accounting to default in batches; erase run/conversation/widget/visitor/MCP key/provider/request ids and replace call keys | Keep time, token/cost/model/role accounting for platform billing and budgets; no tenant/user correlations |
| `mcp_oauth_clients` | Hard delete in committed batches | Retain default tenant rows |
| `mcp_oauth_states` | Hard delete in committed batches | Retain default tenant rows |
| `mcp_oauth_tokens` | Hard delete in committed batches | Retain default tenant rows |
| `mcp_servers` | Hard delete in committed batches | Retain default tenant rows |
| `messages` | Hard delete in committed batches | Retain default tenant rows |
| `model_roles` | Hard delete in committed batches | Retain shared platform registry/keys; remove all org-owned registry and vaulted credentials |
| `models` | Hard delete in committed batches | Retain shared platform registry/keys; remove all org-owned registry and vaulted credentials |
| `organizations` | Delete organization id last | Keep other organizations |
| `outbox` | Hard delete in committed batches | Keep platform deletion job payload (org id only); tenant job payloads are deleted |
| `providers` | Hard delete in committed batches | Retain shared platform registry/keys; remove all org-owned registry and vaulted credentials |
| `run_steps` | Hard delete in committed batches | Retain default tenant rows |
| `runs` | Hard delete in committed batches | Retain default tenant rows |
| `secrets` | Hard delete in committed batches | Retain shared platform registry/keys; remove all org-owned registry and vaulted credentials |
| `sessions` | Hard delete in committed batches | Retain operator identity/session under default; any tenant-owned rows are removed |
| `tool_sources` | Hard delete in committed batches | Retain default tenant rows |
| `tools` | Hard delete in committed batches | Retain default tenant rows |
| `users` | Hard delete in committed batches | Retain operator identity/session under default; any tenant-owned rows are removed |
| `widget_visitors` | Hard delete in committed batches | Retain default tenant rows |
| `widgets` | Hard delete in committed batches | Retain default tenant rows |
| `deleted_organization_usage` | No tenant-scoped rows | Keep default-owned org id and aggregate cost/token snapshot, with no user identifiers; also fences late writes |

Redis cleanup runs before deleting SQL identifiers. It removes whole-segment org/run/widget/visitor keys, HMAC visitor counters and matching messages from shared streams/DLQs. Shared platform/IP counters remain; they contain only keyed hashes, no org or user names. Ragx owns its own complete purge; core accesses it only through its signed API. Its platform tombstone retains only org id/time for late-request rejection, shared collections preserve other orgs, the tenantless embedding cache is invalidated, and Phoenix is unchanged.

Validation: `go test ./tests/integration -run TestOrganizationDeleteHTTP -count=1` with the normal testcontainers environment. Tests cover success, ragx 404/5xx recovery, exact confirmation, default refusal, repeat requests and redelivery, interrupted batch resumption, every tenant table, secrets, Redis and org B isolation.


Redis identifiers include provider/MCP IDs and durable chat outbox references, so model snapshots, OAuth locks and orphaned run streams are purged even after parent rows have gone.
