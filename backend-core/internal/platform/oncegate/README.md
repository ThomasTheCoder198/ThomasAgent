# oncegate

## Purpose
"First time we saw this key" across core processes: Redis `SET NX` with a TTL. Used so an operator alert fires once per (widget, scope, day) (M7 R14) however many requests are blocked.

## Entry points
- `New(redis, keyPrefix)`, `Gate.First(ctx, key, ttl) (bool, error)` (`oncegate.go`)

## Dependencies
- Uses: Redis
- Used by: `widget/service` (`WidgetBudget`)

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/platform/oncegate -count=1
```

## Conventions
- A Redis error is returned, never read as "first": the caller decides what an unavailable gate means.
