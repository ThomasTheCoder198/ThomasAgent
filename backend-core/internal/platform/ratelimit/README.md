# Rate limit

## Purpose
Fixed-window budgets counted in Redis by one Lua script (`INCR`, then `PEXPIRE` on the first hit or when the key lost its TTL). Used by the public widget routes (M7) and, for its identity hash, by the login limiter.

## Entry points
- `Limit{Name, Max, Window}`, `Decision{Allowed, RetryAfter}`, `Limiter` (consumer-side interface), `RedisLimiter`, `NewRedisLimiter(redis, keyPrefix, hmacKey)` (`limiter.go`)
- `RedisLimiter.Peek`: reads a counter without counting; refused only once the count is above `Max`. Used by callers that count failures only (MCP key authentication).
- `Identity(hmacKey, value)`: keyed HMAC-SHA256, hex; the only form in which an identity reaches Redis or a log
- `DetailRetryAfterSeconds`: the one spelling of the `RATE_LIMITED` detail `retryAfterSeconds`, which clients and the `Retry-After` header read

## Dependencies
- Uses: Redis, `internal/errors`, `platform/config` (minimum secret length)
- Used by: `auth/limiter` (identity hash), widget services (M7 7.3+), MCP key authentication and per-key rate (`mcpserver/service`), the run's tool quota (`chat/service`), and the controllers that set `Retry-After`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/platform/ratelimit -count=1
```

## Conventions
- Key = `prefix:limitName:hex(hmac(identity))`. Independent limit names and identities have independent counters.
- `RetryAfter` comes from `PTTL` and is set only when the hit is refused.
- A Redis error, a short HMAC key or an invalid `Limit` returns `ErrInternalError` (with the cause); the limiter never decides to allow on failure. Callers choose: public widget routes **fail closed** (answer `429 RATE_LIMITED` with `retryAfterSeconds` = the limit window and log once); the login limiter keeps rejecting the login.
- The multi-budget login script stays in `auth/limiter` (three keys counted atomically); only the identity hash is shared.
