# features/chat

## Purpose

Core's `line: "composio"`, source `Composio` and unprefixed meta-tool names map to the existing orange `cmp` line through
`components/lines.ts`; live external calls use a connecting orb. Unavailable-source statuses are identified only by
`data.key` (`mcp_unavailable` / `composio_unavailable`) and render core's localized label verbatim. When initial steps fold,
these notices stay outside the disclosure, exactly once, including after reload. Composer totals use the existing all-source tool-sources endpoint.

The chat surface in the Editorial Trust system (`ifixai.ai-design.md`): the agent's run drawn as a line inside each message
(stations, Thinking Orbs, approvals), the answer with citation pills (file glyph + section name, ×N for repeats, hover/focus card, touch sheet), the composer, and the evidence
panel (ragx preview with highlighted blocks, sources, Run Inspector). An empty thread opens on a hero. It does not persist
anything; core owns history.

## Entry points

- MCP stations use the shared blue line tokens and a `connecting` Thinking Orb while running. Status labels
  `mcp_unavailable` and `composio_unavailable` keys retain core-localized labels after the answer settles;
  unknown progress labels remain literal and trailing transient progress is still removed.
  The composer tool total uses the same source endpoint as the Agent Tools editor, independent of source kind.
  Mock markers `[mock:mcp]` and `[mock:mcp-unavailable]` cover streamed and reloaded MCP parts.
  Composio stations remain deferred until the owner's live setup.

- `widgets/`: strict declarative `output.ui` renderer for table/cards/file/connect/chart; unknown and invalid UI
  keeps the generic summary. Connect links count down to expiry and then disable; they recheck the org's
  accounts on mount, focus/visibility return and a visible-only 5-second interval until connected or expired.
  `ChatOrgContext.ts` supplies the conversation's org, including stored messages, independently of shell selection.
  See `widgets/README.md` for limits and safe URL rules.

Historical messages keep unanswered `approval-responded` calls labelled interrupted after another turn starts;
only the newest message uses the latest run's status. Stale-approval recovery reads are invalidated when a new
turn starts, so a late response cannot replace that turn's messages or run record.

- `ChatPage.tsx` — server half for `/chat` and `/chat/[id]`; takes `fresh` from the new-chat route, which minted the id itself, and then does not ask core for that conversation (it cannot exist yet; the read only produced a WARN 404 per render, 3a.fu-6 D3). It resolves the current org (`getCurrentOrg`, a failed org list is the retryable service error, no org is `NoOrgState`), then loads the conversation, the org's Agents and the model choice. A failed Agent list shows the service error with its request ID. A stored conversation brings its own scope; a new one starts on the org's first Agent (`scope.ts` `scopeOfAgent`).
- `ChatSurface.tsx` — client orchestrator; keeps the chosen Agent in state and derives the live scope from it (`scopeOfAgent`) for a new chat, while a stored conversation keeps core's scope (R12). A new chat in an org without Agents gets an `EmptyState` linking to `/agents` instead of the composer; `useChatSession.ts` composes the session from small hooks: `useChatStream` (AI SDK `useChat` on `transport.ts`; every failure becomes one catalog `ApiError`), `useChatActions` (send, retry, approval), `useRunControls` (Stop, Steer) and `useRunRecord` (core's `lastRun`, the stream failure, and the refetch that keeps the thread equal to what core stored).
- `run-view.ts` — the only module that knows the UI Message Stream parts; every station and segment id is unique within a message (core numbers a run's reasoning parts `r1`, `r2`, … per run, so a parked turn and its continuation in one message repeat `r1`: the first keeps its id, a later one gets its part index appended, stable across renders and across a reload); maps a message to stations (reasoning, status, tool, and the owner's `data-steer` notes), text, citations (numbered from the `S{n}` `sourceId`, never from order), flags (`data-citations`, by citation number), the compaction notice (`data-compaction`), usage and the context window (`data-usage.contextWindow`, R18). A tool part that is `output-denied` gets `ToolStation.closedReason` (`denied`, or the `expired`/`stopped`/`superseded` reason core wrote in `approval.reason`); an `approval-responded` part whose run already ended (`RunViewContext.lastRunStatus` is `failed`, `cancelled` or `completed`) is an `error` station with `closedReason: "interrupted"`. A reload during a live continuation (`running`) keeps the normal in-progress look, and `travelled` leaves closed stations out of the route.
- `approvals.ts` — `closePendingApprovals` and `supersedePendingApprovals` close pending signs as `output-denied` with the Stop/supersede reason, mirroring core (R4, R5). `STALE_APPROVAL_CODES` includes `TOOL_APPROVAL_CLOSED`, `TOOL_APPROVAL_NOT_FOUND` and a parked Stop's `RUN_NOT_ACTIVE`; `stoppedElsewhere(status)` is true for the stored statuses `resumed`, `completed` and `failed`: a parked Stop answered 202 with one of them means another tab or the server already settled the run.
- `api.ts` — `steerRun` (`POST …/runs/{runId}/steer`, 202), `stopRun` (`POST …/runs/{runId}/stop`, idempotent 202 with the run's stored status, so a run that already ended or was resumed is a 202, not an error; an unknown run is `NOT_FOUND`; the result carries the response's `X-Request-Id`) and `fetchConversation` (the stored detail with its `lastRun`).
- `stream-error.ts` — `toStreamError` turns whatever `useChat` reports into an `ApiError`: core's JSON envelope for a failure before the stream (R5), the catalog code a streamed `error` part carries (Q9), else the network error. `toolErrorText` does the same for a failed tool. The SDK drops an error part's `requestId`, so the transport remembers the id it sent (core stores and echoes it).
- `run-notice.ts` + `components/RunNotice.tsx` — what the thread says about a run that did not end in an answer here: **stopped** ("Câu trả lời bị dừng giữa chừng", the run's request id and Retry — W7), **failed** (catalog message of `lastRun.errorCode`, also after a reload), **stream** (the error this tab just saw) and **runCap** (`RUN_BUDGET_EXCEEDED`, D2: the per-run cost cap, read from the stream's error part or `lastRun.errorCode`; it says the answer may be missing while tool results and sources are kept, and offers Retry and a link to `/settings#budget-guard`; the cap shown is read from `GET /api/v1/budget` when the notice mounts) and **elsewhere** ("Đang trả lời ở nơi khác": the session polls the conversation every `RUNNING_POLL_INTERVAL_MS` until the run ends) and **awaitingApproval** (a parked run, M3a: not an error and drawn as nothing in the thread; the approval sign is the thread's say and `useChatSession` turns it into `approvalPending` for the composer hint). A `resumed` run has no notice: the last run of a chain is its continuation, and a failed continuation shows its own. A `RUN_STREAM_INCOMPLETE` error refetches the conversation and replaces the thread with what core stored.
- `useBudgetRefusal.ts` — D1: a send refused with `BUDGET_DAILY_EXCEEDED` (HTTP 402, `details` `spentUsd`, `limitUsd`, `resetsAt`, `scope` `platform|org`) started nothing in core. The hook keeps the typed text, puts the thread (and, for a new chat, the address bar) back to what core stored, and exposes the refusal; `ChatSurface` shows `features/budget` `BudgetNotice` above the composer, which waits (`blocked`) and takes the draft back (`restore`). Raising today's cap clears the refusal, the draft stays and focus returns to the field. `run-notice.ts` leaves this code to the notice, and `useChatStream` does not toast it.
- `useConversationTitle.ts` — core names a new conversation inside its first run and stores the title before the stream ends (R13), but the header and the sidebar's Recent list were drawn before that. When the first stream of a new chat ends cleanly (`ready`, with an assistant message, which `start` creates once core has stored the conversation) it reads the conversation list once (`fetchRecents`), shows the stored title in the header and calls `announceRecent` (`features/shell/recents.ts`), which `RecentsList` listens to. It deliberately does not call `router.refresh()`: `/chat` and `/chat/[id]` are different page segments, so a refresh remounts the surface and drops a run or an approval decision still going in the tab. No polling; a refused first send (402, network failure) reads nothing, because nothing is stored under that id; a failed read leaves "Hội thoại mới" until the next navigation.
- `contract.ts` — org-scoped paths (`CHAT_PATHS`), constants (`KB_TOOL_NAMES`, `SOURCE_ID_PATTERN`, `MESSAGE_MAX_RUNES`, `STEER_MAX_RUNES`, `APPROVAL_REASON`, `SETTLED_RUN_STATUSES`), `ClosedReason` and the AI SDK message typing. `CitationLocator` aliases the core wire shape with file, version and block identifiers.
- `transport.ts` — `toChatBody` (pure: newest message only, `modelId` and `agentId` kept only when strings), `regenerateTarget` (pure: the last message's id, which `retry` passes to `regenerate()` because the AI SDK sends no `messageId` otherwise and core answers 400 without it; core replaces the last answer, or keeps the user's message when no answer was saved) and `createChatTransport`.
- `server.ts` — `listRecents(orgId)`, `getConversation(orgId, id)` (another org's id answers not-found) and `getModelChoice(orgId)` (default model = the org's effective `chat.default`, resolved by paging `GET /models?capability=chat` until found since core has no `GET /models/{id}`; never the first listed model; also returns provider names and `hasModels`) and `loadChatModels()` (every chat model, for the Agents page names).
- `components/ModelPicker.tsx` — composer model chip: Popover + Command, `useCursorList` 20 per page with the search sent to the server as `q`, `capability=chat`; rows show name, provider and mono modelRef (`registry/components/ModelRowText`). FB-6fix D1/D7.
- Citations (FB-6fix D2/D3/D5): `citation-normalize.ts` drops a marker-only line whose numbers were all cited earlier (unseen ones join the previous sentence) and puts a space after a cluster glued to the next sentence. The Evidence tab marks and lists only cited passages in citation order, the rest folded under "Other sources (N)"; footer rows read `file › section`.
- `components/` — ChatHeader, ChatHero (`HeroIntro`, `HeroSources`), Composer, AssistantMessage (+ `PendingReply`, `UserMessage`), RunLine, StationMarker, StationContent, ApprovalSign, SummaryRow + MiniLine, RegeneratedAnswer, Answer (+ `remark-citations.ts`), CitationPill (+ `citation-source.ts`), MessageFoot (an absent cost reads "chưa rõ chi phí", never $0.00), SourceBadge.
- `components/AgentPicker.tsx` — the header's Agent chip as a menu (Radix DropdownMenu, `menuitemradio` rows: name, KB name or "KB deleted", check on the current one, link to `/agents`; opening moves focus to the current Agent, not Radix's first row); `ChatHeader` mounts it only on an empty new chat with two or more Agents. A conversation with messages, a stored one or a single Agent keeps a plain chip.
- `components/AgentOrb.tsx` + `OrbNote.tsx` — the only places a Thinking Orb is mounted; `useCssColor.ts` resolves the theme token the orb needs as a hex.
- `evidence/` — EvidencePanel (docked column from xl, right Sheet md–xl, bottom Sheet 85dvh on phones), cached raw file preview loader, block-based PreviewView, SourceList, RunInspector (the live station table while the run streams, `features/inspector`'s waterfall from core once it has settled; it polls open inspections while the panel is open on that tab). An `[n.k]` pill (R10) opens source n with only block k highlighted: `useEvidence` keeps `block`, `PreviewView` takes entry k-1 of the locator's `blockIds` (ragx label order) and marks it `aria-current`; a k that is 0, past the end or not an integer, a plain `[n]`, a source tag or the source list highlights every block of the source. A version mismatch or missing cited block shows the document-changed note; failed preview fetches may be retried.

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

- `data-status.data` carries `{label, key}`: render core's localized `label` verbatim, including its server name.
  Identify `mcp_unavailable` / `composio_unavailable` only by `key` and retain those warnings after settle and
  reload from stored parts. Older parts without a key still display their label; never infer identity from text.
- Tool line colour and name plate come from `toolMetadata` (`{ line, source, durationMs }`), reasoning timing from `providerMetadata.thomas.durationMs`, citation locators from `source-document.providerMetadata.thomas`. Never infer a line from a tool name.
- The transport posts to `/api/v1/orgs/{orgId}/chat` and sends only the newest message (`ChatRequestBody`); the chosen model and, for a new conversation, the Agent (`agentId`, R12) ride in the request `body`.
- `ChatHeader` shows the Agent's name (Bot icon); the Composer's KB pill reads "KB deleted" in destructive text when `scope.kb.missing`, and shows a localized Knowledge Base fallback with an unavailable-name title when `scope.kb.name` is empty. The new-chat Agent picker applies the same fallback to an empty KB name. The run still works without the KB (R8).
- An empty stored conversation uses `shell.untitled` for the header title. The Agent picker's Manage agents row is at least 44px tall on phones.
- When models exist but none is chosen (the org has no `chat.default`), the composer waits for an explicit pick.
- `[n]` and `[n.k]` (block k of source n, R10) markers become 16px raised chips of source `n` only when a source
  numbered `n` exists in the same message; `k` rides along as `block` and the viewer does not use it yet. FB-3b:
  `citation-normalize.ts` runs in `Answer` before Markdown (so stored history is fixed without a migration) and puts
  each marker cluster right after the final punctuation of its sentence (`[1].` and `. [1]` become `.[1]`, a bold or
  list label `**[1]** –` moves to the end of its line, duplicates collapse); unknown numbers, `[S9-x.md]` and code
  stay as written. `remark-citations.ts` wraps word + punctuation + the whole chip cluster in one no-wrap span, so a
  chip never starts a line. The system prompt (`backend-core/internal/chat/service/prompt.go`) asks for the same
  placement with an example; the normaliser is the safety net for models that ignore it.
- Evidence list (FB-3b): `run-view.ts` `citedNumbers` (first-occurrence order over the answer and its regenerated
  text, known sources only) feeds `RunView.cited`; `groupSources` gives `SourceList` the cited sources grouped by
  file (file name heading, rows = section, page, score, chip = the answer's number) and the rest, deduped by file +
  section, behind a collapsed "Nguồn khác (N)" (open when nothing was cited). Long names truncate with "…" and a
  `title`.
- Streaming (FB-3b): `hooks/useSmoothText.ts` reveals streamed answer text at `max(REVEAL_MIN_CHARS, 12% of the
backlog)` per animation frame, stops at word ends, never ends inside an open `[…]` marker, drains within
  `REVEAL_DRAIN_MS` once the stream ends, shows a mounted-finished message whole and is a passthrough under
  `prefers-reduced-motion`.
- Live thinking (FB-3b): while a run streams, its newest steps segment shows only the newest step (live reasoning text
  clamps to two lines) plus a "Chi tiết · N bước" toggle (`aria-expanded`/`aria-controls`) that opens the full trail;
  a pending approval is never folded. Finished messages keep the `SummaryRow` fold. The old step is not animated out
  (the new one rises in via its remount); a reduced-motion user sees the swap at once.
- Steer and Stop address the run of the thread's last message only when that message is the assistant's (`useRunControls`): until `start` adds it, the previous assistant message belongs to a finished run. A finished message drops a trailing status-only segment (`settledSegments`), such as the citation check's "checking citations…".
- Tool colours come only from `components/lines.ts`; an approval card uses its own station's line colour and icon.
- `ChatHeader` renders the shell's menu button only when `pageOwnsHeader(pathname)` says chat owns the mobile bar, so phones never get two bars.
- **Steer** (R17): while a run streams the field stays editable; Enter or the "Gửi chỉ dẫn" button posts the text to `…/runs/{runId}/steer` with the run id from the streaming message's `metadata.runId`. Until that id arrives `canSteer` is false and nothing is posted. The text is capped at `STEER_MAX_RUNES` (`MESSAGE_MAX_RUNES` for a message). `RUN_NOT_ACTIVE` and `STEER_QUEUE_FULL` are catalog toasts. Each `data-steer` part draws as a muted "Bạn đã nhắc: …" note on the run line with a small hollow dot (not a roundel).
- **Approval signs (M3a 3a.5-4)**: a parked run ends with `awaiting_approval` and its stored assistant message keeps `approval-requested` parts, so a reload shows the same sign with working buttons, no error notice, and the composer hint "Gửi tin mới sẽ huỷ yêu cầu duyệt." (the field stays enabled). One sign takes one answer: its three buttons lock after the first click until the stream replaces the sign. "Luôn cho phép" sends `approved: true` with `reason: "always-allow"` (`APPROVAL_REASON.alwaysAllow`) and the sign says in text that it applies to the whole organisation (OD-3). `decide` starts the continuation as this tab's own run (`lastRun` cleared) because the SDK's automatic continuation is a `POST …/chat` carrying the assistant message with `approval-responded` parts. A closed sign (`closedReason`) keeps its card as the record of what was asked, stamped "Đã từ chối", "Đã hết hạn", "Đã dừng", "Đã thay bằng tin nhắn mới" or "Bị gián đoạn", with no buttons. `send` closes every earlier pending sign locally as superseded before the message goes out.
- **Stop**: streaming calls the stop endpoint first (core saves the partial answer), then AI SDK `stop()`. While parked, Stop stays beside Send, addresses the parked run and closes pending tool parts locally as `output-denied` / `stopped` on a cancelled 202. A parked Stop that core answers with 202 and a status other than `cancelled` (`resumed`, `completed`, `failed`) lost a race with another tab: the session takes the same stale path as the missing-run case below (the thread is read again so the station shows its real final state, one eight-second toast says the approval was already handled and quotes the Stop response's own request id) and does not claim "Stopped". A missing parked run (`NOT_FOUND`, re-coded to `RUN_NOT_ACTIVE` for this Stop only so other `NOT_FOUND` failures keep their notice) uses stale-approval recovery to reload the stored conversation and shows a localized already-handled/expired toast with its request ID. A parked `RUN_NOT_ACTIVE` uses the same recovery without an extra toast. Late Stop responses cannot replace a newer turn. A streaming stop answered `NOT_FOUND`/`RUN_NOT_ACTIVE` means the run already ended and raises no toast.
- **Flags and compaction**: a pill whose source has a `data-citations` flag gets a dashed warning outline and a trailing `!` and the label "Trích dẫn này có thể không khớp nguồn" (the primary selected ring wins when both apply); a muted line under the answer counts them. Flags never hide text, and a missing part means "not checked", never "verified". `data-compaction` shows "Đã tóm tắt N lượt trước…" above the message.
- **Regenerated answer (M6 6.2-3)**: `data-citation-regenerated` sets `RunView.regenerated`; the original text segment is untouched and `RegeneratedAnswer` draws a collapsed "Bản trả lời đã kiểm chứng lại" block under it (`aria-expanded`) that holds the second text through `Answer`. Core sends the part only with `CORE_CHAT_CITATION_REGENERATE_ENABLED`; the mock plays it for a question containing `[mock:regenerate]`.
- **Context meter** (R18/O1): input tokens of the last run over `data-usage.contextWindow`, else the chosen model's window; it hides while the ratio is 0. `useAgentToolCount` reads the same Agent tool-sources endpoint as the Agent Tools tab: the app-channel total includes available KB tools and enabled, active, non-off App tools. It refreshes on mount, Agent/org change, window focus and return to a visible tab, without polling (there is no shared client query cache). Same-tab navigation remounts the hook; focus/visibility picks up other-tab source and policy changes. The composer hides the tool chip until the current Agent's count loads; failures replace any stale total with an inline, wrapping composer status at all widths, using localized catalog text and the request ID. Background mount/focus/visibility reads never toast; a successful refresh restores the count. Only the latest refresh for the current Agent can update the count.
- A tool's `output` is ragx's `data` (Q8): `kb_search` shows passages from documents or "no passage was relevant enough", `kb_read_section`/`kb_outline`/`kb_list_documents` only a label; a tool error's text is a catalog code (Q9) shown in the user's language. `StationContent` renders `MCP_TOOL_FAILED` with Composio-specific vi/en copy when the source is Composio; MCP and other catalog errors retain their catalog copy.
- Orbs are mounted only through `AgentOrb`/`OrbNote` (tint from a CSS token) over `components/Orb.tsx`, which is never paused for reduced motion; tests mock `@/components/Orb` because jsdom has no canvas.
- `/chat` creates a fresh draft conversation; `/chat/[id]` renders the workspace 404 state when that conversation is missing.

## Common failures

- Stations appear all at once → the stream is buffered by compression → core must send `Cache-Control: no-transform` (S8).
- Approval click does nothing → `sendAutomaticallyWhen` needs `lastAssistantMessageIsCompleteWithApprovalResponses` and core must continue the same assistant message.
- A decision toasts "Yêu cầu duyệt đã được xử lý hoặc đã hết hạn" → core refused it (`TOOL_APPROVAL_CLOSED` 409, or `TOOL_APPROVAL_NOT_FOUND`): answered in another tab, expired, stopped or replaced. The session reads the conversation again (`useRunSync`) and the sign becomes what core stored; nothing is retried. The toast shows the request id for these approval errors and 5xx (`lib/notify.ts`).

The evidence RunInspector delegates completed runs to the shared waterfall; router labels there are translated, including the unknown-route fallback.

- Console: "Encountered two children with the same key, `r1`" → a message holds the parked turn and its continuation, both numbered from `r1` by core → `toRunView` makes the ids unique; never key a station by `part.id` anywhere else.
- A Stop in a second tab shows a toast and the final state, not "Stopped" → core answered 202 `resumed`/`completed` because the first tab already settled the run: expected (Stop is idempotent in core).
- Header says "Hội thoại mới" and Recent lacks the conversation after the first answer → `useConversationTitle` did not fire: the stream ended in `error`, the conversation was never stored, or the list read failed.

## FB-1b collections

FB-1b history transport: conversation metadata carries a bounded preview; server/client loaders read `/messages` pages newest-first and reverse the assembled history into chronological order. Fetch-all is the compatibility path allowed by the brief; incremental load-older UI is deferred to FB-5. No streaming/citation implementation is changed.

Citation previews load only when the hover/focus card or touch sheet opens. Run-view preserves matching `kb_search` result blocks (source number, file and version); those blocks and stored snippets avoid any fetch. Otherwise `CitationPassage` uses the conversation org and the shared Evidence preview cache (org/KB/file/version). The cited blocks are highlighted and clamped to four lines; `[n.k]` selects block k. Loading shows skeleton lines; failed, missing or changed-version previews retain the Evidence fallback.
