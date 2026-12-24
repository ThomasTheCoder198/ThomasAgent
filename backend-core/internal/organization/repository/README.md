# Organization repository

## Purpose
SQL for the `organizations` table. Every method takes the pool or the service transaction and scopes rows by the tenant in ctx, which is `default` for the operator.

## Entry points
- `OrganizationRepo` (`organization_repository.go`)
- `MarkSynced` compares the version ragx holds with the current row; `MarkSyncFailed` applies only to the version sent. `UpdateSettings` increments `settings_version` once per real change.

## Dependencies
- Uses: `organization/model`, `platform/orgsql` (the live-org predicate), `platform/postgres`, `platform/tenant`
- Used by: `organization/service`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/organization/repository -count=1
```

## Conventions
A duplicate name (case-insensitive) becomes `CONFLICT` with the field `name` / `TAKEN`. Status values are bound from the `model.RagxStatus*` constants; only the migration's CHECK keeps literals.


## Organization deletion

DeletionRepo owns lifecycle advisory locks, cancellation and billing snapshots, cleanup identifiers and FK-safe tenant table discovery. DeleteBatch commits at most the configured number of tenant rows; llm_usage batches retain accounting under the platform tenant after clearing run, conversation, visitor, widget, provider and request correlations and replacing call keys. Tenant tables are discovered from PostgreSQL catalog metadata so newly added tenant tables cannot silently escape deletion.


CleanupIdentifiers also reads durable chat outbox payloads, so run/widget/visitor Redis keys remain attributable even after their conversation or run row was deleted.


## Organization restore window (2026-11-14)

SoftDelete and Restore preserve business data; Restore maps a reused active name to ORG_NAME_TAKEN. NextDue locks only expired, unstarted rows with SKIP LOCKED. Restore and StartPurge run in service transactions under the same organization row lock. Active-name uniqueness excludes deleted_at rows.
