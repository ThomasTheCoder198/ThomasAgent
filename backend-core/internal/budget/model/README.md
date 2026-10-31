# Budget model

## Purpose
Domain types of the cost caps: `Limits` (daily and run cap) and `Status` (limits, today's override, effective cap, spend,
unpriced calls, next reset); `OrgLimits` / `OrgStatus` (6.2-5: optional caps, `nil` = no org cap) and the refusal scopes
`ScopePlatform` / `ScopeOrg`. No behaviour beyond `USDScale`, the 6-decimal scale of the money columns.

## Entry points
- `budget.go`

## Dependencies
- Uses: standard library only
- Used by: `budget/repository`, `budget/service`, `budget/dto`

## Run & test
```bash
cd backend-core
go build ./internal/budget/model
```

## Conventions
Money is `float64` USD (index "Money"); Postgres stores `numeric(14,6)` and the repository reads it as `::float8`.
