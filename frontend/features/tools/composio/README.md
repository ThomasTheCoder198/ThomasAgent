# Composio Tools

## Purpose

Browse Composio's toolkit catalog and connect org-shared accounts using the platform credential. Toolkits are internal ids; operators choose by name, category and description.

## Entry points

- `ComposioPanel.tsx`: the toolkit catalog (shared-account note, capacity notice near the cap), then the meta tools with their refresh. It mentions the platform only when something is wrong: the administrator notice when no key is configured, a destructive alert when Composio is unavailable or rejects the request. There is no removal control (owner 2026-11-11): the key is the platform's, and an org leaves a toolkit through Disconnect / Turn off.
- `constants.ts` `COMPOSIO_META_TOOLS`: the meta tools that have a readable title and summary in `composio.meta.*`; the row keeps Composio's name beside it in mono and the model-facing description under the chevron. All of them load as one page (`COMPOSIO_META_TOOLS_PAGE_SIZE`).
- `ToolkitCatalog.tsx`: searchable, category-filtered cursor pager; the Connected scope is complete even when a toolkit is outside the current catalog pages. When a Connect ends without any account (popup closed, window over, Cancel) the toolkit is withdrawn through `toolkit_withdraw.ts`; a toolkit with an account (even needs re-auth) is never withdrawn.
- `ToolkitRow.tsx`, `ToolkitLogo.tsx`: state-specific actions, confirmation for disconnect/turn off, safe HTTPS logos with an initial fallback.
- `useToolkitConnect.ts`: popup authorization for account-based toolkits, live per-toolkit status polling, callback/focus handling; no-auth toolkits enable without opening a window.
- `toolkit_status_watcher.ts`: polls `GET /composio/toolkits/{slug}` (not the catalog) every 3 s, on window focus, on a same-origin message from the popup and once when the popup closes; it stops when the state changes or after 2 minutes. `useToolkitConnect` is held by `ToolkitCatalog` (above the list) so a new search, scope or category does not cancel a Connect in flight.
- `ConnectedNotice.tsx` and `app/tools/composio/connected/page.tsx`: the page core gives Composio as `callback_url` (`CORE_COMPOSIO_CALLBACK_URL`, a fixed absolute URL, no parameters). It posts `thomas:composio-connected` to `window.opener` (same origin) and closes itself; it never redirects.
- Logos are plain `<img>` (`referrerPolicy="no-referrer"`, lazy, fixed 24px box, initial-letter fallback); the frontend sets no CSP, so no `img-src` entry is needed for `logos.composio.dev`.
- `api.ts`, `server.ts`, `types.ts`: org-scoped requests (the UI never calls `DELETE /composio`) and generated contract aliases.

## Dependencies

Toolkit state is read live from core; only the global toolkit catalog is cached there. Account ids and authorization URLs remain server-side except for the one validated URL opened by the operator. Uses shared fetch/CSRF handling, generated DTOs, notifications, next-intl, shared `PagedList` and shadcn controls.

Rendered by `/tools`; mock core serves a synthetic catalog and org-specific account state.

## Run & test

`bun run test -- features/tools/composio`; `bun run typecheck`; `bun run lint`.
With dev:mock running, `bun run e2e -- e2e/composio.spec.ts` using mock owner environment.

## Conventions and failures

`configured` reports platform key presence; no API key input is rendered. Missing configuration shows the localized administrator notice. Connect adds the toolkit to the org session; disconnect removes every live account before removing the toolkit from that session. A failure keeps the toolkit enabled so the operator can retry. No-auth toolkits only toggle session enablement.

The session exposes the same meta tools regardless of enabled toolkit count, so the 50-toolkit cap does not increase the Agent tool count. Capacity is shown near the limit; reaching the limit produces a localized explanation. The sandbox tools start off. Catalog failures keep the current page and expose Retry with the request id when available.
