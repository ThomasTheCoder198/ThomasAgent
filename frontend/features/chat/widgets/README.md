# Declarative tool widgets

## Purpose

Render untrusted `output.ui` data from App and MCP tool stations without executing external code.
Composio's connect widget is deferred by the owner; `connect` follows the unknown-type summary path.

## Entry points

- `schema.ts`: Zod boundary, unknown-field stripping, HTTPS URL sanitization, named display limits.
- `ToolWidget.tsx`: validated table, cards, file and chart dispatch; called by `components/StationContent.tsx`.
- `TableWidget.tsx`: keyboard-scrollable shadcn table with a sticky header, at most 200 rows and a +N note.
- `CardsWidget.tsx`: ruled result items, at most 50 with a +N note; lazy fixed-aspect images without referrers.
- `FileWidget.tsx`: file name, optional MIME type and byte count; unsafe URLs leave plain text.
- `ChartWidget.tsx`: bar/line chart, at most 500 total series points; pointer/touch tooltip and expandable data table.

## Dependencies

Uses Zod, next-intl, shadcn Table, and Usage's geometry, grid, tooltip and pointer/size hooks.
No new package, HTML injection, iframe or external script is involved. All links require HTTPS and
open with `noopener noreferrer nofollow`. React escapes all displayed data. Malformed/unknown
widgets keep the existing generic outcome summary. Rows/items beyond the display cap are counted;
over-limit or mismatched chart series are invalid. Limits apply to total chart points across series.

## Run & test

From `frontend/`: `bun run test features/chat/widgets`, then `npx playwright test e2e/tool-widgets.spec.ts`
against `npm run dev:mock` with the documented mock-owner credentials. `[mock:widgets]` streams all
supported widgets plus invalid, unknown and connect fallbacks through normal chat persistence.

## Common failures

- Missing link/image: the URL is not an absolute HTTPS URL.
- Generic summary: the UI type/shape is unknown, malformed, or a chart exceeds its point cap.
