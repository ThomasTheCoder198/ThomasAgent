# Composio Tools

## Purpose

Manage the selected org's Composio connection using platform configuration and org-scoped connected accounts.

## Entry points

- `ComposioPanel.tsx`: platform notice, status, toolkits, paged meta tools (shared ToolRow) with refresh, and removal confirmation. The org panel has no key action (FB-4b).
- `ToolkitPicker.tsx`: immediate add/remove with slug, duplicate and count validation.
- `ConnectedAccounts.tsx`: accounts through `PagedList` (5 per page, `/composio/accounts?limit&cursor`); Làm mới remounts it.
- `api.ts`, `server.ts`, `types.ts`: org-scoped requests and generated contract aliases.
- `validation.ts`: named limits matching the core default toolkit cap and slug format.

## Dependencies

Toolkit updates and refresh return metadata only; tool lists load through the cursor Pager with limit 5, including after mutations. Mutation helpers never collect every tool page.

Uses shared fetch/CSRF handling, generated DTOs, notifications, next-intl and shadcn.
Rendered by `/tools`; mock core imports the pure input validator for synthetic fixtures.

## Run & test

`bun run test -- features/tools/composio`; `bun run typecheck`; `bun run lint`.
With dev:mock running, `bun run e2e -- e2e/composio.spec.ts` using mock owner environment.

## Conventions and failures

`configured` reports platform key presence and exposes toolkit editing. No API key input is rendered. Missing configuration shows the localized administrator notice.
Toolkit changes invalidate the session; they do not preload tools. Policies come from core (OD-2).
One line explains that the sandbox tools start off. Accounts are fetched live a page at a time; a failed page keeps the page on screen with a Retry row. No stored keys, connect URLs, session IDs or private endpoints appear here.
