# Organization service

## Purpose
Business rules and transactions for organizations, and the synchronous ragx provisioning call.

## Entry points
- `OrganizationService` (`organization_service.go`): list, list for a member (`WithMemberOrgs`, via `MemberOrgLister` = `membership/service.MembershipDirectory`), get, create, update, provision
- `RagxProvisioner`: the one ragx call this service makes (satisfied by `*ragx.Caller`)
- Audit action names (`audit_events.go`)

## Dependencies
- Uses: `organization/repository`, `platform/ragx`, `platform/retry`, `platform/audit`, `platform/postgres`, `platform/tenant`
- Used by: `organization/controller`, `organization/middleware` (as `OrganizationLookup`), `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/organization/service -count=1
```

## Conventions
Never hold a transaction across the ragx call: commit the row, then provision. The call runs under the org's own id as tenant (the App token's `oid`) on a context detached from the request's cancellation. Ids that are not UUIDs, including `default`, are `NOT_FOUND` before any query.

`savePatch` skips an unchanged patch, so the repository increments `settings_version` only for a real edit. Provisioning sends that version and records the version ragx returns; the repository handles concurrent completions.


## Organization deletion

`DeleteOrganization` soft-deletes with the retention/clock injected through `WithDeletionRetention`, cancels work, and audits atomically. It preserves ragx state and data. `RestoreOrganization` and `RetentionService.EnqueueDue` serialize on the org row; only the scheduler snapshots billing and starts the existing purge job. A stale purge delivery for an active or restorable org is ignored. Purging failures remain visible and DELETE can retry them; repeat soft DELETE never shifts the original deadline or queues a purge.

`RetentionService` takes an injected clock and batch bound. The periodic runner owns its boundary logs, request IDs and RED metrics. See the parent README for HTTP behavior, configuration and storage retention.
