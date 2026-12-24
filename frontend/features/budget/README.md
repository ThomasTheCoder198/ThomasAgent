# features/budget

## Purpose

The web side of core's budget guard (M4.1): the two caps in Settings, the notice that explains a refused send
and raises today's cap, and the run-cap lookup. A refusal carries `details.scope` (`platform` | `org`, M6 6.2-5): an `org` refusal says "Your org used {spent} of {limit} today" (the org's own spend and cap) and its raise goes to `POST /api/v1/orgs/{orgId}/budget/raise-today`. Core owns every rule (caps, UTC day, effective cap, refusal);
this module edits and displays them. It does not write the Usage page (`features/usage`).

## Entry points

- `api.ts` — `getBudget`, `updateBudget` (`PUT /api/v1/budget`) and `raiseToday` (`POST /api/v1/budget/raise-today`), plus `updateOrgBudget` and `raiseOrgToday` for `/api/v1/orgs/{orgId}/budget` (`server.ts` `getOrgBudgetStatus` reads it for Settings); the core client adds the CSRF header. `server.ts` — `getBudgetStatus` for server components (a `Loaded` value, so a failure shows in the row).
- `useBudgetDraft.ts` + `BudgetSection.tsx` — the **Budget guard** row of the Settings platform tab: both caps as money fields (`usd-input.ts` checks required numeric values greater than zero; core enforces its configured maximum and reports field errors), today's spend meter, the reset time (00:00 UTC), a raised cap and the unpriced-call count. The draft lives in `SettingsModels` beside the role draft so both feed one sticky Save bar; fresh server data never overwrites a field that is being edited.
- `BudgetNotice.tsx` — shown above the chat composer when a send is refused with `BUDGET_DAILY_EXCEEDED` (`refusal.ts` reads `spentUsd`, `limitUsd`, `resetsAt` off the error `details`): "Đã dùng {spent} / {limit} hôm nay. Ngân sách đặt lại lúc {resetsAt}." and the button **Nâng trần hôm nay**.
- `RaiseTodayDialog.tsx` — the new cap for today only; the minimum is the cap that refused plus one cent. Success calls `raiseToday`, toasts, then `onRaised` (the chat clears the refusal, keeps the draft and focuses the field).
- `OrgBudgetSection.tsx` + `useOrgBudgetDraft.ts` — the **Org budget** row of the Settings **org** tab (M6 6.2-5): this org's own daily and per-run caps (an empty field is "no org cap", sent as `null`; `0` is rejected by `validateOptionalUsd`), the org's own spend, a raised cap, **Raise today's cap** (opens `RaiseTodayDialog` with `orgId`) and **Clear caps** (PUT both `null`). Like the platform row, its draft lives in `SettingsModels` and joins the page's one sticky Save bar and the "leave this tab?" prompt (ifixai.ai-design.md Settings; `combineCaps` in `features/settings/save-bar.ts`); raising and clearing are direct actions, and a raise refreshes the row. The draft starts over when the sidebar switches org. `SpendMeter.tsx` is the meter both rows draw.
- `UsdInput.tsx` is the money field of both rows and the raise dialog; `BudgetStatusNotes.tsx` is the raised-cap and unpriced-call lines both rows end with.
- `useRunCap.ts` — the per-run cap in force, read when the run-cap notice (`features/chat`) mounts.
- `format.ts` — `formatResetsAt`: the reset time is always shown in UTC. `contract.ts` — paths and the Settings anchor `#budget-guard`.

## Dependencies

- Uses: `lib/api/client`, `lib/core/types` (generated `BudgetStatus`, `BudgetLimits`, `BudgetRaise`), `lib/format` (`formatCost`), `lib/useNotify`, `components/ui` (shadcn), `components/ui/SaveBar` (through Settings).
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
- Platform routes are session-only (R11): no org in the path. The org routes carry the org in the path (`ORG_BUDGET_PATHS`) and core takes the tenant from `RequireOrg`.

## Common failures

- Save stays disabled → a cap is empty, 0 or not a number → fix the field named in its message.
- The raise is refused (`VALIDATION_FAILED`) → the typed amount is not above the cap in force → type a larger one.
- Every send is refused → today's spend reached the effective cap → raise today's cap or the saved daily cap.

## Members (RBAC C5)

`BudgetRefusal` is either the full figures or `{ scope, amountsHidden: true }` (core keeps only `details.scope` for a member without `usage.read`). `BudgetNotice` shows the figures and the raise button only to the admin; a member reads "contact an administrator". `useRunCap` makes no request for a member (the budget is admin-only).
