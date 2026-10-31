# features/chat

## Purpose

The chat surface in the Editorial Trust system (`DESIGN.md`): the agent's run drawn as a line inside each message
(stations, Thinking Orbs, approvals), the answer with numbered citation roundels, the composer, and the evidence
panel (ragx preview with highlighted blocks, sources, Run Inspector). An empty thread opens on a hero. It does not persist
anything; core owns history.

## Entry points

- `ChatPage.tsx` — server half for `/chat` and `/chat/[id]`; resolves the current org (`getCurrentOrg`, a failed org list is the retryable service error, no org is `NoOrgState`), then loads the conversation, the org's Agents and the model choice. A failed Agent list shows the service error with its request ID. A stored conversation brings its own scope; a new one starts on the org's first Agent (`scope.ts` `scopeOfAgent`).
- `ChatSurface.tsx` — client orchestrator; keeps the chosen Agent in state and derives the live scope from it (`scopeOfAgent`) for a new chat, while a stored conversation keeps core's scope (R12). A new chat in an org without Agents gets an `EmptyState` linking to `/agents` instead of the composer; `useChatSession.ts` composes the session from small hooks: `useChatStream` (AI SDK `useChat` on `transport.ts`; every failure becomes one catalog `ApiError`), `useChatActions` (send, retry, approval), `useRunControls` (Stop, Steer) and `useRunRecord` (core's `lastRun`, the stream failure, and the refetch that keeps the thread equal to what core stored).
- `run-view.ts` — the only module that knows the UI Message Stream parts; maps a message to stations (reasoning, status, tool, and the owner's `data-steer` notes), text, citations (numbered from the `S{n}` `sourceId`, never from order), flags (`data-citations`, by citation number), the compaction notice (`data-compaction`), usage and the context window (`data-usage.contextWindow`, R18).
- `api.ts` — `steerRun` (`POST …/runs/{runId}/steer`, 202), `stopRun` (`POST …/runs/{runId}/stop`, idempotent 202; an unknown run is `NOT_FOUND`) and `fetchConversation` (the stored detail with its `lastRun`).
- `stream-error.ts` — `toStreamError` turns whatever `useChat` reports into an `ApiError`: core's JSON envelope for a failure before the stream (R5), the catalog code a streamed `error` part carries (Q9), else the network error. `toolErrorText` does the same for a failed tool. The SDK drops an error part's `requestId`, so the transport remembers the id it sent (core stores and echoes it).
- `run-notice.ts` + `components/RunNotice.tsx` — what the thread says about a run that did not end in an answer here: **stopped** ("Câu trả lời bị dừng giữa chừng", the run's request id and Retry — W7), **failed** (catalog message of `lastRun.errorCode`, also after a reload), **stream** (the error this tab just saw) and **runCap** (`RUN_BUDGET_EXCEEDED`, D2: the per-run cost cap, read from the stream's error part or `lastRun.errorCode`; it says the answer may be missing while tool results and sources are kept, and offers Retry and a link to `/settings#budget-guard`; the cap shown is read from `GET /api/v1/budget` when the notice mounts) and **elsewhere** ("Đang trả lời ở nơi khác": the session polls the conversation every `RUNNING_POLL_INTERVAL_MS` until the run ends). A `RUN_STREAM_INCOMPLETE` error refetches the conversation and replaces the thread with what core stored.
- `useBudgetRefusal.ts` — D1: a send refused with `BUDGET_DAILY_EXCEEDED` (HTTP 402, `details` `spentUsd`, `limitUsd`, `resetsAt`, `scope` `platform|org`) started nothing in core. The hook keeps the typed text, puts the thread (and, for a new chat, the address bar) back to what core stored, and exposes the refusal; `ChatSurface` shows `features/budget` `BudgetNotice` above the composer, which waits (`blocked`) and takes the draft back (`restore`). Raising today's cap clears the refusal, the draft stays and focus returns to the field. `run-notice.ts` leaves this code to the notice, and `useChatStream` does not toast it.
- `contract.ts` — org-scoped paths (`CHAT_PATHS`), constants (`KB_TOOL_NAMES`, `SOURCE_ID_PATTERN`, `MESSAGE_MAX_RUNES`, `STEER_MAX_RUNES`) and the AI SDK message typing. `CitationLocator` aliases the core wire shape with file, version and block identifiers.
- `transport.ts` — `toChatBody` (pure: newest message only, `modelId` and `agentId` kept only when strings), `regenerateTarget` (pure: the last message's id, which `retry` passes to `regenerate()` because the AI SDK sends no `messageId` otherwise and core answers 400 without it; core replaces the last answer, or keeps the user's message when no answer was saved) and `createChatTransport`.
- `server.ts` — `listRecents(orgId)`, `getConversation(orgId, id)` (another org's id answers not-found) and `getModelChoice(orgId)` (default model = the org's effective `chat.default`; never the first listed model).
- `components/` — ChatHeader, ChatHero (`HeroIntro`, `HeroSources`), Composer, AssistantMessage (+ `PendingReply`, `UserMessage`), RunLine, StationMarker, StationContent, ApprovalSign, SummaryRow + MiniLine, RegeneratedAnswer, Answer (+ `remark-citations.ts`), CitationRoundel, MessageFoot (an absent cost reads "chưa rõ chi phí", never $0.00), SourceBadge.
- `components/AgentPicker.tsx` — the header's Agent chip as a menu (Radix DropdownMenu, `menuitemradio` rows: name, KB name or "KB deleted", check on the current one, link to `/agents`; opening moves focus to the current Agent, not Radix's first row); `ChatHeader` mounts it only on an empty new chat with two or more Agents. A conversation with messages, a stored one or a single Agent keeps a plain chip.
- `components/AgentOrb.tsx` + `OrbNote.tsx` — the only places a Thinking Orb is mounted; `useCssColor.ts` resolves the theme token the orb needs as a hex.
- `evidence/` — EvidencePanel (docked column from xl, right Sheet md–xl, bottom Sheet 85dvh on phones), cached raw file preview loader, block-based PreviewView, SourceList, RunInspector (the live station table while the run streams, `features/inspector`'s waterfall from core once it has settled; it polls open inspections while the panel is open on that tab). A version mismatch or missing cited block shows the document-changed note; failed preview fetches may be retried.

## Layout

- One centred `max-w-3xl` column (16px gutters, 24px from md) holds hero, thread and composer.
- Empty thread: from md the hero (64px `working` orb — `breathing` reads as still at that size — Newsreader title, one muted line), the composer and the tool-source chips sit in the vertical middle; below md the hero takes the top third and the composer stays docked at the bottom. The composer keeps one place in the tree, so its focus survives the first send.
- Before the first part of a reply: a 32px `solving` orb with "Thinking…" (`role="status"`). Later waits for the model (after a finished reasoning or tool station, a failed or denied tool, or a steer note, until the next part) add a transient thinking stop to the run line: the model's ring with a 20px `solving` orb, a brain icon and the same "Thinking…" label (`role="status"`, polite). `isThinking` (`run-view.ts`) decides it from the live message only; it is never stored or sent. It is not drawn while reasoning streams, a tool runs, or text streams, nor after a finished text part (the "writing the answer" note stays). A trailing progress label (core's `data-status`) remains visible beside the thinking stop until the next output. Live station: a 20px orb tinted with its line colour (KB searching, other tools connecting, model solving); while the answer text streams a 20px `composing` orb sits under it. Under `prefers-reduced-motion` orbs keep running at 0.6x speed (owner decision 2026-10-16).
- Evidence: Escape/overlay close apply to the Sheets (modal Radix); the docked column closes with its button.

## Dependencies

- Uses: `ai` 7 / `@ai-sdk/react` 4, `react-markdown` + `remark-gfm`, `thinking-orbs`, `lib/api/client` (CSRF headers), `lib/useNotify`, `components/ui` (shadcn), `components/lines`, `features/shell` (menu button, `pageOwnsHeader`).
- Used by: `app/(workspace)/chat/*`.

## Run & test

```bash
npx vitest run features/chat
npm run e2e -- e2e/chat.spec.ts
```

## Conventions

- Tool line colour and name plate come from `toolMetadata` (`{ line, source, durationMs }`), reasoning timing from `providerMetadata.thomas.durationMs`, citation locators from `source-document.providerMetadata.thomas`. Never infer a line from a tool name.
- The transport posts to `/api/v1/orgs/{orgId}/chat` and sends only the newest message (`ChatRequestBody`); the chosen model and, for a new conversation, the Agent (`agentId`, R12) ride in the request `body`.
- `ChatHeader` shows the Agent's name (Bot icon); the Composer's KB pill reads "KB deleted" in destructive text when `scope.kb.missing`. The run still works without the KB (R8).
- An empty stored conversation uses `shell.untitled` for the header title. The Agent picker's Manage agents row is at least 44px tall on phones.
- When models exist but none is chosen (the org has no `chat.default`), the composer waits for an explicit pick.
- `[n]` and `[n.k]` (block k of source n, R10) markers become roundels of source `n` only when a source numbered `n` exists in the same message; `k` rides along as `block` and the viewer does not use it yet.
- Steer and Stop address the run of the thread's last message only when that message is the assistant's (`useRunControls`): until `start` adds it, the previous assistant message belongs to a finished run. A finished message drops a trailing status-only segment (`settledSegments`), such as the citation check's "checking citations…".
- Tool colours come only from `components/lines.ts`; an approval card uses its own station's line colour and icon.
- `ChatHeader` renders the shell's menu button only when `pageOwnsHeader(pathname)` says chat owns the mobile bar, so phones never get two bars.
- **Steer** (R17): while a run streams the field stays editable; Enter or the "Gửi chỉ dẫn" button posts the text to `…/runs/{runId}/steer` with the run id from the streaming message's `metadata.runId`. Until that id arrives `canSteer` is false and nothing is posted. The text is capped at `STEER_MAX_RUNES` (`MESSAGE_MAX_RUNES` for a message). `RUN_NOT_ACTIVE` and `STEER_QUEUE_FULL` are catalog toasts. Each `data-steer` part draws as a muted "Bạn đã nhắc: …" note on the run line with a small hollow dot (not a roundel).
- **Stop**: the button calls the stop endpoint first (core saves the partial answer), then AI SDK `stop()`. A stop answered `NOT_FOUND`/`RUN_NOT_ACTIVE` means the run already ended and raises no toast.
- **Flags and compaction**: a roundel whose number has a `data-citations` flag gets a warning ring and the label "Trích dẫn này có thể không khớp nguồn" (the primary selected ring wins when both apply); a muted line under the answer counts them. Flags never hide text, and a missing part means "not checked", never "verified". `data-compaction` shows "Đã tóm tắt N lượt trước…" above the message.
- **Regenerated answer (M6 6.2-3)**: `data-citation-regenerated` sets `RunView.regenerated`; the original text segment is untouched and `RegeneratedAnswer` draws a collapsed "Bản trả lời đã kiểm chứng lại" block under it (`aria-expanded`) that holds the second text through `Answer`. Core sends the part only with `CORE_CHAT_CITATION_REGENERATE_ENABLED`; the mock plays it for a question containing `[mock:regenerate]`.
- **Context meter** (R18/O1): input tokens of the last run over `data-usage.contextWindow`, else the chosen model's window; it hides while the ratio is 0. The Composer's tool count is the Agent's real tools (`tool-count.ts`: the four KB tools, none once the KB is deleted).
- A tool's `output` is ragx's `data` (Q8): `kb_search` shows passages from documents or "no passage was relevant enough", `kb_read_section`/`kb_outline`/`kb_list_documents` only a label; a tool error's text is a catalog code (Q9) shown in the user's language.
- Orbs are mounted only through `AgentOrb`/`OrbNote` (tint from a CSS token) over `components/Orb.tsx`, which is never paused for reduced motion; tests mock `@/components/Orb` because jsdom has no canvas.
- `/chat` creates a fresh draft conversation; `/chat/[id]` renders the workspace 404 state when that conversation is missing.

## Common failures

- Stations appear all at once → the stream is buffered by compression → core must send `Cache-Control: no-transform` (S8).
- Approval click does nothing → `sendAutomaticallyWhen` needs `lastAssistantMessageIsCompleteWithApprovalResponses` and core must continue the same assistant message.

The evidence RunInspector delegates completed runs to the shared waterfall; router labels there are translated, including the unknown-route fallback.
