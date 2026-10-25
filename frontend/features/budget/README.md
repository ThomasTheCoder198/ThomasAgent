# features/budget

## Purpose

The web side of core's budget guard (M4.1): the two caps in Settings, the notice that explains a refused send
and raises today's cap, and the run-cap lookup. Core owns every rule (caps, UTC day, effective cap, refusal);
this module edits and displays them. It does not write the Usage page (`features/usage`).

## Entry points

- `api.ts` — `getBudget`, `updateBudget` (`PUT /api/v1/budget`) and `raiseToday` (`POST /api/v1/budget/raise-today`); the core client adds the CSRF header. `server.ts` — `getBudgetStatus` for server components (a `Loaded` value, so a failure shows in the row).
- `useBudgetDraft.ts` + `BudgetSection.tsx` — the **Budget guard** row of the Settings platform tab: both caps as money fields (`usd-input.ts` checks required numeric values greater than zero; core enforces its configured maximum and reports field errors), today's spend meter, the reset time (00:00 UTC), a raised cap and the unpriced-call count. The draft lives in `SettingsModels` beside the role draft so both feed one sticky Save bar; fresh server data never overwrites a field that is being edited.
- `BudgetNotice.tsx` — shown above the chat composer when a send is refused with `BUDGET_DAILY_EXCEEDED` (`refusal.ts` reads `spentUsd`, `limitUsd`, `resetsAt` off the error `details`): "Đã dùng {spent} / {limit} hôm nay. Ngân sách đặt lại lúc {resetsAt}." and the button **Nâng trần hôm nay**.
- `RaiseTodayDialog.tsx` — the new cap for today only; the minimum is the cap that refused plus one cent. Success calls `raiseToday`, toasts, then `onRaised` (the chat clears the refusal, keeps the draft and focuses the field).
- `useRunCap.ts` — the per-run cap in force, read when the run-cap notice (`features/chat`) mounts.
- `format.ts` — `formatResetsAt`: the reset time is always shown in UTC. `contract.ts` — paths and the Settings anchor `#budget-guard`.

## Dependencies

- Uses: `lib/api/client`, `lib/core/types` (generated `BudgetStatus`, `BudgetLimits`, `BudgetRaise`), `lib/format` (`formatCost`), `lib/useNotify`, `components/ui` (shadcn), `features/agents` (`SaveBar`, through Settings).
- Used by: `features/settings` (the row), `features/chat` (notice, run-cap lookup).

## Run & test

```bash
cd frontend
bun run test -- features/budget
bunx playwright test e2e/budget-usage.spec.ts   # against `bun run dev:mock`
```

## Conventions

- Money is shown with `Intl.NumberFormat(locale, { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 4 })`.
- Days are UTC (D3): never show the reset time in the viewer's zone.
- Platform routes are session-only (R11): no org in the path.

## Common failures

- Save stays disabled → a cap is empty, 0 or not a number → fix the field named in its message.
- The raise is refused (`VALIDATION_FAILED`) → the typed amount is not above the cap in force → type a larger one.
- Every send is refused → today's spend reached the effective cap → raise today's cap or the saved daily cap.
