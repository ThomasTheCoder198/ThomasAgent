# Widget repository

## Purpose
SQL for the `widgets` table (and the two reads the registry needs from `conversations` and `llm_usage`). Every method scopes by the tenant in ctx.

## Entry points
- `WidgetRepo` / `NewWidgetRepo` (`widget_repository.go`): `GetByAgent`, `GetByAgentForUpdate`, `Insert`, `Update`, `UpdateKey`, `Delete`, `CountConversations`, `SpendSince`.

## Dependencies
- Uses: `widget/model`, `platform/postgres`, `platform/tenant`, named catalog errors
- Used by: `widget/service`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
No row is found → `WIDGET_NOT_FOUND`; a unique violation → `WIDGET_ALREADY_EXISTS`. `SpendSince` sums `llm_usage.cost_usd` for the widget (unknown cost adds nothing).

Caps are stored as SQL `numeric(12,4)` after decimal rounding in the model and read as the budget package's `float64`. Ledger sums remain SQL numeric until the result is scanned.
