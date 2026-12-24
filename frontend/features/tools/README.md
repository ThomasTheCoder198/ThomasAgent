# tools

## Purpose

Manage the selected organization's Custom Apps through core's generated contracts. The index is three tabs (Apps, Máy chủ MCP, Composio; `?tab=`, no counts) of ruled rows, five per page. A detail page has tabs Công cụ, Phiên bản, Kết nối, Lịch sử gọi. A tool row is a chevron, the name over a one-line description, and a three-way policy group that saves on tap; the chevron opens the model-facing description (a 160px scrolling window, no box), the widget switch and the facts. A caller may give a row a readable title and summary (`ToolList` `present`, used for Composio meta tools).

## Entry points

- `tool-state.ts`: App availability follows active-version membership; MCP/Composio availability follows the generated `missing` field, independently of App versions.

- `mcp/`: MCP registry, status, write-only header credentials, OAuth redirect/return, test/refresh and tool review. `/tools/mcp/[serverId]` uses the selected org. App, MCP and Composio index sections fail independently.
- `composio/`: platform-key notice (no key input), searchable cursor-paged toolkit catalog, org-shared account status, connect/disconnect actions, meta-tool refresh and shared tool rows. Slugs stay internal. No-auth toolkits enable without opening a popup; sandbox tools start off per OD-2 with editable policies. DTO aliases come from generated core contracts.

- `contract.ts`: encoded org paths, the manifest byte ceiling, policy values, documentation URL, `TOOLS_PAGE_SIZE` (5), the route and page links (`TOOLS_ROUTE`, `appPage`, `mcpPage`, `toolsTabHref`), `TOOLS_TABS`/`toolsTabOf` (an unknown `?tab=` falls back to Apps) and the detail tab ids.
- `pages.ts`: one `PageSource` per paged list (apps, MCP servers, Composio accounts/tools, App tools/versions, MCP tools, tool calls), all `cursorSource` over `?limit=5&cursor=`.
- `api.ts`: upload/activate/delete, tool PATCH, source replacement, cursor call history.
- `server.ts`: App metadata and signing keys; only an explicit APP_NOT_FOUND/404 becomes not-found. Tools, versions and calls are loaded by the client lists, one page at a time. `getAgentSources` stays for the Agent tab.
- `components/`: index, loading shapes, mutation dialogs, versions, tools, connection and calls.
  Tool rows show Timeout and Failure mode only for Apps; MCP/Composio do not supply those execution settings.
- `/tools`, `/tools/[appId]`: selected-org server routes. `/app-contract.md` serves the shipped developer contract.

## Dependencies

Uses generated `lib/core/types.ts`, shared fetch/CSRF/request-id handling, `useNotify`, next-intl catalogs, and shadcn controls. `WEB_CORE_PUBLIC_URL` optionally supplies core's public origin for JWKS; otherwise the relative path includes guidance. Never infer JWKS from the frontend origin.

## Run & test

Run `bun run test -- features/tools 'app/(workspace)/tools'`, `bun run typecheck`, `bun run lint`. With dev:mock running, `bun run e2e -- tools.spec.ts`. The drift test checks the byte ceiling against core config. Upload validates UTF-8 bytes and extensions locally; core validates manifest semantics. Failed mutations preserve drafts or restore saved values. Calls never display payloads or tokens.

Composio: `bun run test -- features/tools/composio` and `bun run e2e -- e2e/composio.spec.ts` with mock owner environment (`e2e/README.md`). Synthetic keys only; real Composio verification follows 3b.5-3 in a separate verifier step.

## FB-1b collections

Metadata and mutation responses carry no collection arrays. The Tools pages page the sub-resources for real (FB-5c); the Agent tab still assembles full lists through the `*All` fetchers.

## FB-5c lists

Every list is `components/PagedList` (the shared `usePagedList` + `Pager`; arrow keys page). Lists reload by remounting: the server pages pass a fresh `renderKey` on every render, so `router.refresh()` after an upload, activation, refresh or delete restarts them from page one. A tool policy save does not refresh (the row keeps its saved value). Note for FB-7: the source-row stem is `w-1` (4px) in the line colour, the nearest default to the mocked 3px; no new token was added.

Source rows link with the source name as their accessible name; trailing Open labels are omitted. Detail breadcrumbs link to Tools and the matching index tab.
