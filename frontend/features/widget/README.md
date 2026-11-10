# features/widget

## Purpose

The operator's Widget tab on an Agent (`/agents/{id}?tab=widget`): create the Agent's one widget, switch it on, manage the allowed
sites, appearance, source and identity options, spend caps and retention, copy the embed snippet, rotate the public key and delete
the widget. It also lists the widget's visitors and opens their read-only transcripts (and erases a visitor). It does not own the visitor-facing chat (that is the `widget/` package served by core).

Core's registry API is `GET/PUT/DELETE /api/v1/orgs/{orgId}/agents/{agentId}/widget` and `POST …/widget/rotate-key`; types come
from `lib/core/api.gen.ts` (`Widget`, `WidgetInput`). No widget yet is `WIDGET_NOT_FOUND`, which the tab treats as the empty state.

## Entry points

- `server.ts` — `getAgentWidget(orgId, agentId)`: `Loaded<Widget | null>`; `null` is "no widget yet", any other failure is carried to the tab with its request id.
- `components/WidgetTab.tsx` — the tab: empty state (one click creates the widget off, no origins, caps empty, the UI language), load-failure state with Retry, or the editor. Reports dirty/saving to the page so leaving the tab is guarded.
- `components/WidgetForm.tsx` — the settings rows (availability, appearance, visitors, limits). `components/OriginsField.tsx` — the allowlist: add field with inline validation, per-row remove, row-level message from core's `details.origin`.
- `components/EmbedSection.tsx` — the snippet, copy, and key rotation behind a confirm that says existing embeds stop working.
- `useWidgetDraft.ts` — draft, validation, one PUT with toast and refresh; `draft.ts` — pure state/validation/payload mapping and core error mapping; `origin.ts` — `validateOrigin`, mirroring core's R3 normalisation.
- `preview/` — the bot preview on the tab: `WidgetPreview` (the widget's own bubble, bottom-right, lifted above the Save bar; opens a panel, full-screen at ≤480 px, Escape closes and refocuses the bubble), `previewBundle` (loads the generated `public/widget-preview` bundle at runtime; missing → "run `task widget:build`" hint, never a crash), `usePreviewFrame` (mounts the frame into a shadow root, remounts on draft edits, keeps the chat client), `preview.ts` (`previewConfigOf` from the unsaved fields; `restrictCitations` applies core's public projection to the operator stream), `previewApi` (the frame's chat transport on the operator's own `POST /orgs/{org}/chat` with the session cookie: no visitor, no public key, no widget cap; conversation id is client-made and sent as `X-Conversation-Id` to the client). Production code never imports `widget/src` values (types only), so the Next build keeps its root.
- `visitors/` — `VisitorsSection` (list → visitor → conversation → transcript, drilled in place), `VisitorList` (table, cursor paging, skeleton/error via `RemoteBoundary`), `VisitorDetail` (conversations, erase behind `ConfirmDelete`), `Transcript` (the chat's `UserMessage`/`AssistantMessage`, `historical`, no composer or Inspector), `useVisitorPages`/`useRemote` (loading derived, stale answers dropped).
- `api.ts`, `contract.ts` — requests and the limits mirrored from core (`WIDGET_MAX_ORIGINS`, greeting runes, retention bounds, dev http hosts). Core stays the authority.

## Dependencies

- Uses: `features/budget/usd-input` (cap parsing: `,` or `.`, empty = no cap), `components/ui/SaveBar`, `features/knowledge-bases/components/ConfirmDelete`, shadcn controls in `components/ui`.
- Used by: `features/agents/AgentSettings.tsx` (tab `widget`), `features/agents/server.ts` (`getAgentPage` loads the widget).

## Run & test

```bash
cd frontend
bunx vitest run features/widget
bun run lint && bunx tsc --noEmit
```

## Conventions

- A widget cannot be on without an origin: the switch is disabled with none, and removing the last origin switches it off.
- Caps are sent as numbers (core rounds to four decimals); an empty field is `null` (no cap). Zero blocks all spend; the maximum is 99999999.9999, matching core's numeric(12,4) bound.
- Origins are stored normalised (`validateOrigin`), so the list shows what core stores; a trailing slash is forgiven, any longer path is refused before URL parsing can repair it. Empty ports, port zero, backslashes and embedded whitespace are refused.
- A failed load never mounts editable state; Retry mounts it from the recovered response rather than treating an existing widget as absent.
- The tab has its own Save bar (the Agent draft's bar stays for the other tabs); a key rotation updates only the key and snippet, never the unsaved fields.
- Saving disables settings, key rotation and deletion together so a PUT cannot race a destructive operation.

- Visitor label is name, else email, else the first 10 characters of the id. Erase removes the visitor, conversations and messages; core keeps `llm_usage` rows with `visitor_id` NULL, so spend totals stay.
- Erasing all loaded visitors keeps Load more available while a next-page cursor exists; a failed later page preserves the loaded rows and retries the same cursor.
- The transcript is the operator view (stored parts unfiltered, citations not clickable); `MessageFoot` hides the Inspector button when no `onInspect` is given.

## Common failures

- Hydration warnings mentioning `caret-color: transparent` during a screenshot indicate Playwright's caret-hiding DOM mutation. Use the E2E `capturePage` helper; do not suppress React hydration warnings. `widget.test.tsx` also verifies SSR-to-client hydration and the hydrated Switch interaction.

- Origin row shows "Core refused this site address" → core's `WIDGET_ORIGIN_INVALID` for that index (e.g. IDN it cannot encode) → edit or remove the row.
- Snippet shows `localhost:8085` → `CORE_WIDGET_PUBLIC_ORIGIN` is the dev value → set it in the core deployment config.
- Tab says it could not load the widget → core down or the widget feature disabled → Retry; the request id is shown.

## FB-1b collections

Operator transcript fetchers follow all `/messages` pages and render chronological history; each request is bounded. Public widget transport loads one newest message page instead of relying on inline full history.

Visitor API tests use a typed fetch mock and verify cursor query forwarding and the shared pagination response.
