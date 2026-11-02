# Composio Tools

## Purpose

Manage the selected org's Composio connection without exposing stored credentials.

## Entry points

- `ComposioPanel.tsx`: status, refresh, shared ToolRow policies/review and removal confirmation.
- `ComposioKeyDialog.tsx`: password input; clear on close, success or failed submission; never read back.
- `ToolkitPicker.tsx`: immediate add/remove with slug, duplicate and count validation.
- `ConnectedAccounts.tsx`: live accounts, skeleton, empty/error states and manual retry.
- `api.ts`, `server.ts`, `types.ts`: org-scoped requests and generated contract aliases.
- `validation.ts`: named limits matching the core default toolkit cap and secret validator.

## Dependencies

Uses shared fetch/CSRF handling, generated DTOs, notifications, next-intl and shadcn.
Rendered by `/tools`; mock core imports the pure input validator for synthetic fixtures.

## Run & test

`bun run test -- features/tools/composio`; `bun run typecheck`; `bun run lint`.
With dev:mock running, `bun run e2e -- e2e/composio.spec.ts` using mock owner environment.

## Conventions and failures

`hasKey` exposes toolkit editing even when `configured` is false. Refresh/accounts require configuration.
Toolkit changes invalidate the session; they do not preload tools. Policies come from core (OD-2).
Off sandbox tools have an explanation. Accounts are fetched live; failed reads clear stale rows and include
request ID when supplied. No stored keys, connect URLs, session IDs or private endpoints appear here.
