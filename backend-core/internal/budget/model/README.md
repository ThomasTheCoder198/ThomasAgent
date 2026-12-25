# Budget model

## Purpose
Domain types of the cost caps: `Limits` (daily and run cap) and `Status` (limits, today's override, effective cap, spend,
unpriced calls, next reset); `OrgLimits` / `OrgStatus` (6.2-5: optional caps, `nil` = no org cap) and the refusal scopes
`ScopePlatform` / `ScopeOrg`. `USDScale` is the 6-decimal scale of the money columns. `DetailScope` / `DetailResetsAt` are
the refusal details and `UTCDay` the day every daily cap (platform, org, widget, MCP key) is counted over.

## Entry points
- `budget.go`, `refusal.go` (details keys, `ScopeOnly`), `day.go` (`UTCDay`)

## Dependencies
- Uses: standard library, `internal/errors`
- Used by: `budget/repository`, `budget/service`, `budget/dto`, `chat/service`, `eval/service`, `widget/service`, `mcpserver/service`

## Run & test
```bash
cd backend-core
go test ./internal/budget/model -count=1
```

## Conventions
Money is `float64` USD (index "Money"); Postgres stores `numeric(14,6)` and the repository reads it as `::float8`.
