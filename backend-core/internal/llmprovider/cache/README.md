# Selectable model cache

## Purpose
Store persisted provider model snapshots in Redis, including UUIDs, source and operator capability edits. Upstream-only models and credentials never enter this cache.

## Entry points
- `NewModelCache(*redis.Client)` receives core's existing `platform/redisx` connection.
- `Load`, `Replace`, `Invalidate` implement the service-owned `ModelCache` interface.

## Dependencies
- Uses: go-redis v9, `llmprovider/model`, `internal/errors`.
- Used by: `llmprovider/service.ModelCacheService`, wired by `cmd/core`.

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/llmprovider/cache -count=1
```

## Conventions
`core:models:<providerId>:current` points to a JSON array at `core:models:<providerId>:<uuidVersion>`. The service supplies rows ordered by bytewise display name then model UUID. Both keys receive `CORE_LLM_MODEL_CACHE_TTL` (default `1h`). Each replacement atomically publishes a fresh version, repoints current and deletes the previous version.

Invalidation deletes the snapshot and leaves an expiring pointer to a nonexistent version (a tombstone). Atomic compare-and-set replacement prevents readers holding an older version from restoring invalidated data. Tombstones share the snapshot TTL; they are cache misses. Atomic Load avoids transient misses during replacement. The supported Redis deployment is core's standalone Redis, not Redis Cluster (scripts touch multiple keys).

## Common failures
- Missing/expired pointer or snapshot: service refills from persisted rows.
- Redis or JSON decoding error: service warns once and falls back to DB paging; committed mutations remain successful.
