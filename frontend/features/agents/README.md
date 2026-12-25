# features/agents

## Purpose

Agents list, create and delete, and per-Agent settings: name and description, instructions, the one attached Knowledge Base,
the read-only KB tools (always automatic; App and MCP tool policies live on the Tools page), model overrides per role. Everything is
scoped to the current org (`/api/v1/orgs/{orgId}/agents`). Edits stay in a local draft until one PATCH saves exactly
what changed.

A save reports its outcome by toast (`useNotify`): "Saved" on success, the localized catalog message (plus the
request ID for 5xx) on failure. The name field keeps its inline validation error.

Creating an Agent asks for a name, an optional description and one of the org's KBs (the first by default); a taken
name (`CONFLICT` with `details.fields` naming `name`) stays on the field until edited, never in a toast. A failed KB
list shows the route's 404 state when missing, a retryable service error for 5xx, or a catalog refusal with Retry for
other errors on `/agents`; Create appears only after the KB list loads, and only a successfully loaded empty list opens
the no-KB dialog. Deleting an Agent also deletes its conversations (the confirmation says so); the KB and its files stay in ragx.
An Agent whose KB ragx no longer has (`kbMissing`) shows a destructive "KB deleted" badge in the list and the header.

## Entry points

- `components/ToolsTab.tsx` keeps the existing grouped source picker and one whole-set draft across Apps, MCP servers and Composio. Each `SourceGroup` independently requests `GET agents/{id}/source-options?kind=&q=&scope=&cursor=&limit=10` through `usePagedList` and the shared `Pager`. Search is debounced; changing search or scope returns each group to page one. Ordering is core's `(name,id)` keyset order, with no browser re-sorting. Each group has row-shaped skeletons, its own request ID and Retry, and reserves list height across pages.
- Scope counts and each group's "X of Y on" come from `meta.counts` for the same search. They describe the **stored** selection. Under On, stored rows switched off remain in their server page until saved. Newly enabled draft rows are pinned above that page (deduplicated by source ID), filtered by the same search and marked Unsaved. These extra draft rows are outside the 10 stored rows per page; this keeps changes reversible without asking core to filter on untrusted draft state. Saving reloads groups from page one with authoritative counts.
- `server.ts` loads the small stored source-ID selection once via the existing GET, without listing Apps, MCP servers, connections or tool definitions. `source-options.ts` uses generated DTOs and maps them with `sourceOptionRow`. The browser caches only metadata for pages visited, preserving every unlisted stored ID in the draft. Unreachable/auth-required MCP and non-ok Composio rows retain their saved state with disabled switches.
- `useAgentToolSources.ts` debounces `POST agents/{id}/tool-sources/preview` with the whole draft set, cancels stale previews, and falls back to the stored budget while loading or on failure. PUT remains the authority for the cap. Counts reuse PUT's offer eligibility; invalid runtime schemas may still be dropped by `BuildToolset`.
- Search matches literal name or slug **case- and accent-insensitively**, including Vietnamese đ/Đ → d through core's `unaccent` wrapper. `source-filter.ts` keeps pinned unsaved rows consistent with core and shares its fold with mock core; persisted filtering and counts remain owned by core.

- `AgentList.tsx` — server-rendered ruled rows for `/agents`: the whole row is a link; name over description, then `AgentMeta` (beside the name from md, stacked below it on phones). Empty list shows the shell `EmptyState` inviting the first Agent.
- `api.ts` — `createAgent(orgId, input, locale)` and `deleteAgent(orgId, id, locale)`; client-side mutations through `apiFetch` (CSRF headers).
- `components/NewAgentDialog.tsx` — `NewAgentDialog` (name, description, KB Select; no KB in the org → a note linking to the KB page and a disabled Create) and `NewAgentButton`, the `/agents` header action; success opens the new Agent's page.
- `components/DeleteAgentSection.tsx` — the Overview tab's last row: destructive button plus `ConfirmDelete`; on success back to `/agents`.
- `AgentListSkeleton.tsx`, `AgentSettingsSkeleton.tsx` — Skeletons shaped like the list rows and the detail page, used by `app/(workspace)/agents/loading.tsx` and `[id]/loading.tsx`.
- `AgentSettings.tsx` — client page for `/agents/[id]`: `AgentHeader`, sticky shadcn underline `Tabs` (scrolls sideways on phones), tab bodies inside a `fieldset` that is disabled while saving, `SaveBar`.
- `components/AgentHeader.tsx`, `components/AgentMeta.tsx` — back link and Newsreader page title, then the meta row (KB badge, line dots + tool count, model in mono) that the list rows share. `kbMissing` turns the KB badge destructive and reads "KB đã bị xoá"; an empty name with `kbMissing=false` gets the localized unavailable-name label.
- `Widget` tab (`features/widget`) — `getAgentPage` also loads the Agent's widget (`widget: Loaded<Widget | null>`; no widget yet is `null`, a failure stays in that tab). The tab saves through its own PUT and Save bar and reports dirty state to `useToolSourceNavigation`, like the Tools tab.
- `components/ui/SaveBar.tsx` (moved, shared) — floating bar (`fixed` to the shell content column via `contain: layout` on `ShellFrame`; card, outline, lift) that rises only while the draft is dirty; Save is the primary Button with `pending`. Its visible marker reserves desktop toast space for both Agent and Settings pages.
- `draft.ts` — `fromAgent`, `diffDraft` (smallest `AgentPatch`; trims the name, empties whitespace-only descriptions), `isDirty`, `draftErrors` (required and too-long, mirroring core's name/description/instructions caps), `canSave`.
- `useAgentEditor.ts` — draft state and `persist()`. While a save is in flight the draft is frozen (`update`/`discard` are ignored), so the server's answer never overwrites typing. A failed save keeps the draft.
- `model-choice.ts` — maps the Select's `__inherit__` sentinel (Radix forbids an empty-string value) to "no override" at the boundary.
- `components/KnowledgeTab.tsx` — a Select; load failure shown as an error; a binding to a KB missing from the list stays selectable as an "unknown Knowledge Base" item with a warning.
- `components/ModelsTab.tsx` — one Select per role (the inherited model is the org's effective role); `ToolsTab.tsx` — a read-only list of the four KB tools, each "Tự động" (ruling C2-3), above the source picker.
- `MCP server` tab (`features/mcpserver`) — the Agent exposed to outside apps (tab id `mcp`, last tab). It loads its own keys client-side (no server prefetch) and has no Save bar: create, edit and revoke are separate requests. Not the Tools-page "MCP client" feature.
- `tab-ids.ts` — tab ids and `TAB_QUERY_KEY` shared by the server page (`?tab=`) and the client.
- `contract.ts` — org-scoped `AGENT_PATHS`, `agentRoles` and the field-length caps. The `Agent` shape is core's generated one (`lib/core/types.ts`).
- `server.ts` — `listAgents(orgId)` and `getAgentPage(orgId, id)`. Everything but the Agent itself comes back as `Loaded<T>` (the org's KBs through the ragx app proxy, models, the org's model roles); the models are paged until every role default and Agent override has a name. A failure renders as an error state, never as an empty list. A missing Agent (`AGENT_NOT_FOUND`) is `null`, which the page turns into not-found.

## Dependencies

- Uses: `components/ui` (Tabs, Select, SegmentedChoice, SettingsSection, Field, Input, Textarea, InlineAlert, Badge, Skeleton, Button), `components` (LineBadge, LineDots), `components/lineIcons`, `features/shell` (PageHeader, EmptyState, MenuButton), `lib/useNotify`, `features/registry/types`, `features/knowledge-bases` (`listKnowledgeBases`), `components/ConfirmDelete`, `features/orgs/contract` (`orgHome`), `lib/api` (`serverFetchResult`, `Loaded`), `lib/core/types`, `lib/ragx/types`.
- Used by: `app/(workspace)/agents/*`.

## Run & test

```bash
cd frontend
npx vitest run features/agents
npm run e2e -- e2e/agents.spec.ts
```

## Conventions

- **Tenancy (AGENTS rule 11):** core must validate that the submitted `kbId` and every model id in `modelOverrides` belong to the caller's tenant, taken from context. The client's values are never trusted; the UI only offers what the tenant's lists contain. The fake core mimics this (a KB the org does not have → `AGENT_KB_INVALID`).
- Exactly one KB per Agent; embedding and rerank roles belong to the KB, so Agents override only `chat.default`, `chat.fast`, `vision`.
- The Tools tab preserves automatic KB tools and loads Apps, MCP servers, Composio and `AgentToolSources` independently. Each failure stays in its own group with request ID and Retry; KB stays visible. Policy remains org-wide on `/tools`.
- `useAgentToolSources.ts` owns a separate source draft and PUT: the server preview reports the draft cap; a preview over the cap cannot save. Pending freezes controls, failures preserve selection and map field errors, success adopts the returned budget, toasts and refreshes. Unlisted enabled source IDs are retained.
- `useToolSourceNavigation.tsx` protects source drafts on tab changes and workspace links with the shared AlertDialog; reload/close uses the browser's unload confirmation. The Tools tab reports its unsaved sources to `AgentSettings` as a `SavePart` (`combine-save.ts`); the page renders the one SaveBar over profile + sources: dirty when either is, Save writes the dirty parts in order (profile, then sources) and stops at the first failure, Discard restores both.
- Creating needs a KB: with none in the org the dialog explains it and Create stays disabled. Core still checks `kbId` (`AGENT_KB_INVALID` 422).
- An empty or whitespace-only name never reaches the network: Save is disabled and the field shows an inline error.

An Agent whose KB is deleted advertises no tools (`AgentMeta` shows 0 and no tool dots; R8). The Models tab says "Org default" when the org's own role supplies the inherited model, "Platform default" otherwise; the deleted-KB alert is one message.

## Common failures

- Save bar never appears → the draft equals the stored Agent after normalising (trimmed name, empty description).
- "Không tải được danh sách …" on the Knowledge or Models tab → core returned 404/5xx for that list; it is reported, not hidden.

Knowledge-tab test KB fixtures include the required describeImages response snapshot (false by default).

The Agents route tests stub `listAgentsFirstPage` with `{ agents, next }`, matching the paged server result while testing KB failure handling.

AgentHeader uses the shared shell Breadcrumb for the Agents ancestor.

## Tabs per role (RBAC C3)

`tab-access.ts` decides which tabs a caller sees: Models is the admin's (only the admin chooses models); Knowledge, Tools, Widget and MCP need the read code of what they list. A disallowed `?tab=` falls back to Overview. `getAgentPage(orgId, id, access)` skips the model, role, KB, tool-source and widget reads the caller may not make.
