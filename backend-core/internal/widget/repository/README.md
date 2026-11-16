# Widget repository

`VisitorRepo` / `NewVisitorRepo` provides tenant- and widget-scoped visitor insert, lock/read, stable keyset pages, conversation summaries, full transcripts, running run discovery, and erase SQL. `Erase` must run in a service transaction after ownership is checked: it nulls `llm_usage.visitor_id` for the tenant's visitor (including rows without widget attribution) and deletes the visitor. Existing composite foreign keys cascade conversations, messages, runs, steps and approvals; ledger rows have no cascade and remain intact.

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

## Public lookups (M7 7.3-1)
`WidgetRepo.GetByKey` is the one widget read that takes no tenant from the context (a visitor's request has only the key); the caller scopes everything after it to the widget's own tenant. `VisitorRepo` adds `GetWithCredential` (with the stored hash, optional row lock), `Touch` and `SetIdentity`.

## Retention
`NewRetentionRepo` reads widget retention policies across tenants for the worker only. Conversation deletion delegates to the conversation repository. Orphan visitor selection is tenant/widget scoped, locks rows, and clears ledger attribution before deletion; the caller must supply a transaction.

`VisitorRepo.VisitorSpendSince` (M7 7.4-3) sums one visitor's `llm_usage` rows on a widget since an instant, for the visitor daily cap; `WidgetRepo.SpendSince` is the widget's own sum.


## Organization deletion

GetByKey excludes deleting organizations for both frame/config lookup and visitor token authentication, immediately stopping public access.


## Organization restore window (2026-11-14)

Public widget lookup and retention discovery exclude deleted organizations. Visitor retention also rechecks deleted_at before selecting rows.
