# Budget DTO

## Purpose
JSON bodies of the budget endpoints and their conversion to and from the domain types.

## Entry points
- `LimitsRequest` (`PUT /api/v1/budget`) and `RaiseRequest` (`POST /api/v1/budget/raise-today`): pointer fields, so a missing
  amount is `VALIDATION_FAILED` / `REQUIRED` and not a silent 0.
- `OrgLimitsRequest` (`PUT /api/v1/orgs/{orgId}/budget`): both keys are required (`NullableUSD` tells a missing key from an
  explicit `null`); a number sets the cap, `null` clears it, so a body naming one cap cannot clear the other by omission.
  `OrgStatusResponse` / `NewOrgStatusResponse` (`OrgBudgetStatus`): caps are `null` while unset, `effectiveDailyUsd` is
  `null` without a daily cap.
- `StatusResponse` / `NewStatusResponse`: `BudgetStatus` of `contracts/openapi/core.v1.yaml`; `todayOverrideUsd` is `null`
  when nothing was raised today.

## Dependencies
- Uses: `budget/model`, `internal/errors`
- Used by: `budget/controller`

## Run & test
```bash
cd backend-core
go build ./internal/budget/dto
```

## Conventions
Field names are the OpenAPI names (`dailyUsd`, `runUsd`); amounts are USD as JSON numbers.
