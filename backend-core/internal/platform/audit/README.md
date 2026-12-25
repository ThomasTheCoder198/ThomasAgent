# Audit

## Purpose

Persists metadata-only audit events and copies the request id from context into `audit_events.request_id`. Audit writes require the trusted tenant from context. Missing scope returns the catalog `INTERNAL_ERROR`; an event tenant never overrides context. Nil metadata is stored as `{}`.
Explicit platform boundaries set the [Platform tenant](../../../../docs/glossary.md) (`default`); business data always uses trusted context, never client or model parameters.

## Entry points

- `Record(ctx, db, Event)` is called by domain services; `Event` carries actor, action, target and metadata.
- `ActorOwner` is the shared fallback `Event.Actor` of operator and member actions; `ActorSystem` that of work no one signed in for.
- When ctx carries a signed-in user (`platform/actor`, set by `RequireSession`), `Record` writes `user:<uuid>` as the actor; `Event.Actor` is only the fallback for system work (jobs, login before a session), so system actors are unchanged.
- `Writer` / `NewWriter()` is `Record` as a value, for services that declare a one-method `AuditWriter` port (rule 2).
- `NewRetention(...).PurgeToolCalls(ctx)` is platform maintenance: it deletes expired `tool.call` rows across tenants in bounded batches, with no tenant context required. Other audit actions remain.
- The worker registers `audit.tool-calls.purge` with the periodic runner (Redis lock, job request ID, RED metrics). Successful runs log `tool call audit purged` with `deleted` and `duration_ms`; failures propagate to the runner for one boundary log.

## Dependencies

- Uses: `postgres.DBTX`, JSON encoding, the `requestid` context and `platform/periodic` (`PurgeInBatches`).
- Used by: core domain services and `cmd/core` (the retention job and the `Writer` it injects).

## Run & test

```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test -p 1 ./internal/platform/audit/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test -p 1 ./tests/integration -run TestAuditRetention -count=1
```

Tests use `pgtest.Start` and migrated Docker Postgres with Ryuk disabled on this host.

## Conventions

Passwords, raw session tokens and secrets must never enter logs, errors or audit metadata. Errors propagate to the boundary for one log and shared HTTP formatting.

Retention uses the typed `AuditRetentionConfig`: `CORE_AUDIT_TOOL_CALL_RETENTION` (2160h / 90 days), `CORE_AUDIT_RETENTION_INTERVAL` (24h), `CORE_AUDIT_RETENTION_TIMEOUT` (10m), and `CORE_AUDIT_RETENTION_BATCH` (1000). The cutoff is fixed once per run and uses strict `<`; batches use the partial `idx_audit_events_tool_calls` index. Each batch commits independently so cancellation or a database error preserves completed progress. The audit timeout bounds the maintenance run and its lock. Runtime configuration instructions live in the [core README](../../../README.md).

## Common failures

- Unsupported JSON metadata or a database insert failure returns an error to the caller.


## Organization restore window (2026-11-14)

Tool-call retention excludes soft-deleted organizations so their rows survive the restore window.
