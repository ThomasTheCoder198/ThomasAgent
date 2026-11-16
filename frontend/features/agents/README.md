# features/agents

## Purpose

Agents list, create and delete, and per-Agent settings: name and description, instructions, the one attached Knowledge Base,
the read-only KB tools (all automatic until M3a brings per-tool policies), model overrides per role. Everything is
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

- `components/ToolsTab.tsx` groups Apps, MCP client connections and the org's one Composio source in one draft, with source-colour headings,
  tool counts and a shared save/discard action. `tool-source.ts` maps generated DTOs into rows;
  unreachable/auth-required MCP rows keep their saved selection but disable their switch and link to server settings.
  Unknown/error rows remain editable; core decides which enabled sources enter the runtime toolset.
  A failed source catalog prevents editing and offers Retry while KB tools stay visible. The server total and cap
  come from `/agents/{id}/tool-sources`; previews apply known source deltas and preserve unlisted source IDs.
  One detail GET per listed MCP server supplies eligible preview counts, excluding off, missing and unreviewed tools; a failed detail read
  keeps the catalog in its retryable error state.
  `GET /composio` supplies its source ID, status and meta tools. Composio counts exclude off/missing/review-pending tools;
  every non-ok status disables the saved switch with localized status and a Tools-page settings link. Catalog failures block editing with Retry.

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
- `components/ModelsTab.tsx` — one Select per role (the inherited model is the org's effective role); `ToolsTab.tsx` — read-only list of the four KB tools, each "Tự động" (ruling C2-3).
- `MCP server` tab (`features/mcpserver`) — the Agent exposed to outside apps (tab id `mcp`, last tab). It loads its own keys client-side (no server prefetch) and has no Save bar: create, edit and revoke are separate requests. Not the Tools-page "MCP client" feature.
- `tab-ids.ts` — tab ids and `TAB_QUERY_KEY` shared by the server page (`?tab=`) and the client.
- `contract.ts` — org-scoped `AGENT_PATHS`, `agentRoles`, the field-length caps and `AgentRow`. The `Agent` shape is core's generated one (`lib/core/types.ts`).
- `server.ts` — `listAgents(orgId)` and `getAgentPage(orgId, id)`. Everything but the Agent itself comes back as `Loaded<T>` (the org's KBs through the ragx app proxy, models, the org's model roles); a failure renders as an error state, never as an empty list. A missing Agent (`AGENT_NOT_FOUND`) is `null`, which the page turns into not-found.

## Dependencies

- Uses: `components/ui` (Tabs, Select, SegmentedChoice, SettingsSection, Field, Input, Textarea, InlineAlert, Badge, Skeleton, Button), `components/metro` (LineBadge, LineDots), `components/lineIcons`, `features/shell` (PageHeader, EmptyState, MenuButton), `lib/useNotify`, `features/registry/types`, `features/knowledge-bases` (`listKnowledgeBases`, `ConfirmDelete`), `features/orgs/contract` (`orgHome`), `lib/api` (`serverFetchResult`, `Loaded`), `lib/core/types`, `lib/ragx/types`.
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
- The Tools tab preserves automatic KB tools and loads Apps and `AgentToolSources` independently. App/source failures keep KB visible, show request IDs and offer Retry. App policy remains org-wide on `/tools`.
- `useAgentToolSources.ts` owns a separate source draft and PUT: server tool count plus known App deltas previews the cap; over-cap edits cannot save. Pending freezes controls, failures preserve selection and map field errors, success adopts the returned budget, toasts and refreshes. Unlisted enabled source IDs are retained.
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
