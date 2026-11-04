# features/usage

## Purpose

The Usage page (`/usage`, M4.1): what core's LLM calls cost, by UTC day, model and role, and how often tools
failed. Core aggregates the ledger; this module reads one summary and draws it. It does not decide budgets
(`features/budget`).

## Entry points

- `chart-primitives.tsx`: shared chart grid and tooltip surface, used by Usage and declarative tool charts.
  `CostByDayChart` exports its measured-width and pointer/touch selection hooks for the same interaction.

- `app/(workspace)/usage/page.tsx` — reads `from`, `to` and `orgId` from the URL search params (`usage-range.ts` `rangeFromParams`: a missing, half-given, malformed or backwards range falls back to the 30-day preset; core validates the maximum), loads `server.ts` `loadUsage` and renders `UsageView`. A failed read is `UsageFailed` (core's own message, request id, never an empty chart) with the filters kept; Retry is offered unless core refused the range (`VALIDATION_FAILED`, `server.ts` `refused`), where the presets are the way out. `loading.tsx` shows `UsageSkeleton`.
- `UsageFilters.tsx` — the filter row shared by `UsageView` and `UsageFailed`.
- `UsageView.tsx` — the page: one filter row (presets 7 days, 30 days, this month UTC; all orgs or the org from the sidebar switcher; both move the URL, and the old numbers stay, dimmed, while the next load), the headline figures (total cost as the one large number, calls, tokens), `CostByDayChart` and `UsageTables`. A range with no calls shows an empty state under the filters.
- `CostByDayChart.tsx` + `chart-geometry.ts` — hand-written SVG bars (no dependency): one ink series, bars at most 24px with a 4px rounded top and a 2px gap, hairline grid, the peak labelled, a tooltip per bar (hover for a mouse; for touch a tap toggles the bar and the tooltip stays until a second tap, a tap outside the chart or Escape, since `pointerleave` follows every finger lift), days without spend keep their slot. The SVG is `aria-hidden`; the same data is a visually hidden `<table>` (the chart's accessible form).
- `IngestHealth` (from `features/jobs`) closes the page for the org picked in the sidebar switcher (M4.2): `app/(workspace)/usage/page.tsx` starts its read alongside the core Usage summary and streams the promise through `UsageIngestSection` in a Suspense slot; `IngestHealthSkeleton` holds its place and a failed read remains inside that section, outside the "no calls" empty state.
- `UsageTables.tsx` — by model (cost, calls, errors, p95 time), by role, tool error rate; `components/ui/Table.tsx` is the shadcn Table.
- `cost-label.ts` — **R3**: the usage rows coalesce an unknown cost to 0 and only `unpricedCalls` marks it, so with unpriced calls a zero-cost row with calls reads "chưa rõ chi phí", never a confident `$0.00`; a row with no calls reads "–".
- `usage-range.ts` — the range as UTC dates (`from` inclusive, `to` exclusive, like core), presets, URL and API queries. `contract.ts` — `GET /api/v1/usage` path. `api.ts` — `getUsage(range, orgId, locale)` (browser); `server.ts` — the server-component read.

## Dependencies

- Uses: `lib/api` (client and server), `lib/core/types` (generated `UsageSummary`), `lib/format`, `components/ui` (SegmentedChoice, Table, Skeleton, InlineAlert), `features/shell` (PageHeader, EmptyState), `features/orgs/server` (current org).
- Used by: `app/(workspace)/usage`.

## Run & test

```bash
cd frontend
bun run test -- features/usage
bunx playwright test e2e/budget-usage.spec.ts   # against `bun run dev:mock`
```

## Conventions

- Every day boundary is UTC (D3); the range is shown as "25 thg 9, 2026 đến 24 thg 10, 2026, UTC".
- Violet is not used for data: bars are ink and turn violet only while hovered or selected by touch.
- The large hero total uses proportional Inter to read as a page headline; detailed costs remain IBM Plex Mono. Per-row unknown cost is a display heuristic: if the aggregate has unpriced calls, a zero-cost row with calls says “chưa rõ chi phí”, since the API has no row-level unpriced count; a genuinely free row can therefore receive this label.

## Common failures

- The page shows the 30-day default for a custom address → the range was refused (over 92 days, backwards, half given) → ask for a narrower range.
- "chưa rõ chi phí" next to a model → its calls had no provider cost and no price row → set the model's price (Settings).


## FB-1b collections
Usage fetchers (`details.ts` `collectUsage`) follow the `/usage` cursor: core keeps complete totals in every response and pages each breakdown array independently, so the fetcher concatenates the arrays across pages for the existing charts.
