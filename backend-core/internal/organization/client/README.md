# Organization clients

## Purpose
Redis run cancellation and tenant cache cleanup for organization deletion.

## Entry points
- NewDeletionCache constructs the adapter from an injected identifier repository, SQL handle, Redis client, scan size and widget limiter HMAC key.
- StopOrganization signals existing run control subscriptions.
- PurgeOrganization removes org/run/widget/visitor keys, hashed visitor counters and matching shared stream entries before SQL identifiers disappear.

## Dependencies
Uses organization/model, postgres, ratelimit, tenant, chat/control and go-redis; used by the organization service and cmd/core composition root. SQL stays in the injected repository.

## Run & test
`go test ./tests/integration -run TestOrganizationDeleteHTTP -count=1` from backend-core with Docker Desktop running.

## Conventions
Match complete key segments, never a substring that could match another organization. Retain shared platform/IP counters. Remove only stream entries whose trusted tenant_id matches.

## Common failures
Redis errors leave the organization deleting; retry after recovery through DELETE.
