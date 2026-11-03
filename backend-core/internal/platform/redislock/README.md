# Redis lock

## Purpose
A short-lived lock that spans core processes (serve and worker), taken with `SET NX PX` and released by a compare-and-delete. It owns no domain rules: callers decide what a busy lock means. The periodic runner keeps its own copy of the same script because its lock also outlives a job run by design.

## Entry points
- `New(client).Lock(ctx, key, ttl)` — one attempt; returns `release`, `acquired` and an error. Satisfies the OAuth service's `RefreshLocker` (`mcp/service`).

## Dependencies
- Uses: go-redis.
- Used by: `cmd/core/mcp_oauth.go` (per-server OAuth refresh lock `lock:mcp-oauth:<serverId>`).

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/platform/redislock -count=1 -p 1
```
Docker Desktop must run for the Redis container.

## Conventions
- The lock is best effort: it expires after `ttl` on its own, so the guarded work must tolerate a rare second holder.
- `release` deletes the key only while this holder's token is still stored, so a late release never frees a newer holder's lock.

## Common failures
- Lock never frees → the holder crashed → it expires after `ttl`.
