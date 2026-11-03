# Declarative tool widgets

## Purpose

Render untrusted `output.ui` data from App, MCP and Composio tool stations without executing external code.

## Entry points

- `schema.ts`: Zod boundary, unknown-field stripping, HTTPS URL sanitization, named display limits.
- `ToolWidget.tsx`: validated table, cards, file, connect and chart dispatch; called by `components/StationContent.tsx`.
- `ConnectWidget.tsx`: HTTPS new-tab action with a hydration-safe countdown to an RFC3339 `expiresAt`;
  expiry removes the URL and disables the action with guidance to ask for a new link. The countdown does not
  announce every second; the expiry message is announced once. `useConnectedToolkit.ts` reuses Tools'
  `listComposioAccounts` client with the conversation's `ChatOrgContext`. One mount check also handles
  expired stored widgets. While the widget intersects the viewport and the document is visible, a live
  link checks on focus/visibility return and every `CONNECT_ACCOUNT_POLL_INTERVAL_MS` (5 seconds).
  A matching ACTIVE toolkit replaces the button/countdown with a localized connected status.
  Checks never overlap; failed background reads leave the link usable and retry at the next check.
  Polling stops on connection, expiry, hiding and unmount; late responses cannot update an unmounted scope.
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
supported widgets plus invalid/unknown fallbacks, expired and unsafe connect links through normal chat persistence.
`e2e/connect-refresh.spec.ts` exercises a simulated connection and reload at 390/1280 in both themes.

## Common failures

- Missing link/image: the URL is not an absolute HTTPS URL.
- Generic summary: the UI type/shape is unknown, malformed, or a chart exceeds its point cap.
