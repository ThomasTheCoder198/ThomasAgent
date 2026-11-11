# Chat service

## Purpose
The agent run, and the API side that starts it: the loop that answers one user message with the Agent's Knowledge Base tools and its enabled Custom App tools (R4, R7–R10,
B2-1…B2-14), and the housekeeping around an answer: the citation check (O4: unsupported claims are flagged in
`data-citations`, the answer is never edited), context compaction (O1, R18, B2-5: older turns are folded into a stored
summary, `data-compaction`) and conversation titles (R13). `RunService.Execute` is the `worker.Executor` of `core worker`, so it runs inside a claimed run, never in
an HTTP handler. It does not claim runs, heartbeat, write the terminal event or relay events to the browser (those are
`chat/worker`, `chat/runstream`); it does not own run rows (`ChatStore`).

## Entry points
- `RunService.Execute(ctx, worker.ExecuteInput)` (`run_service.go`, `run.go`): loads the history, the Agent and the chat
  model, runs the loop, ends the run with the fenced `FinishRun`, and returns the terminal event (`Finish` or `Error`)
  for the handler to write. A lost lease returns `errors.ErrRunLeaseLost` and writes nothing.
- `RunService.Validate(req)`, `RunService.CheckBudget(ctx)` and `RunService.CheckModel(ctx, agentID, requestedModelID)`:
  the pre-run checks the chat endpoint (2b-5) makes before `BeginRun`, so a bad request, a spent daily budget or an
  unusable model is a plain JSON error (R5).
- Files: `step.go` (one streamed model call), `toolset.go` (the per-run toolset: `KBToolDefs` (the embedded fallback), `KBToolSource` / `NewManifestKBSource` / `KBDefsFromManifest` (3a.4-2), `BuildToolset` with the policy and channel filters, sorting and the `CORE_CHAT_MAX_TOOLS` cap), `tools.go` (parallel tool calls: the four ragx KB tools and the Agent's `auto` App tools; scope scrubbing, schema validation of App input,
  `<tool_output>` wrapping, `failureMode`), `tool_audit.go` (the `tool.call` audit row and `InputSHA256`), `sources.go` (run-wide source numbering and `source-document` events), `rewrite.go`
  (the one corrective rewrite), `followup.go` (the follow-up question rewrite), `regenerate.go` (the regenerated answer), `history.go` and `prompt.go` (model input), `decider.go` (the two deciders) and `router.go`
  (the pre-router and its fast path), `citations.go` (claim splitting and the check), `compaction.go` (summary pages)
  and `title.go`. Each persisted `run_steps.detail` is metadata only: router confidence, model prompt rune counts and offered tools, tool call id and validated ragx trace id, citation pair and flag counts, and compaction turn counts. User and document text stays in message parts.

`promptRunes.system` counts the base system prompt and excludes the summary block. `summary` counts that block once. `history` counts text parts and the serialized input/output payloads of tool request and response parts sent to the model.

`ChatService` (`chat_service.go`, ports in `chat_deps.go`) is the API half: `Begin` validates, checks the daily budget, checks the model, begins the run, then publishes its job. The budget check (`ChatChecks.CheckBudget`, D1) comes right after `Validate`, so a malformed request keeps `VALIDATION_FAILED` and a refusal (`BUDGET_DAILY_EXCEEDED`, 402 with `spentUsd`, `limitUsd`, `resetsAt`) happens before the conversation, message, run or outbox row exists, which keeps it a plain JSON answer. It is not a reservation: sends that arrive while the spend is just under the cap may all start (Review Focus 1), and the next send after their spend landed is refused. For a new conversation, `BeginRun` creates the row in the same transaction as the message, run and outbox job; an existing conversation without an `agentId` is resolved before the model check. `Follow` relays the run's events and ends the relay truthfully; `Stop` asks a run to stop. It never runs a model.

`SteerService` (`steer_service.go`) is the steer endpoint's service: it trims and checks the text (non-empty, at most `CORE_CHAT_STEER_MAX_RUNES` runes), proves the run is the caller's and `running` through the tenant-scoped `ActiveRun`, then queues the text on `control.Bus.Steer` (cap `CORE_CHAT_STEER_MAX_PENDING`, expiry `deadline_at + CORE_CHAT_FINISH_TIMEOUT`). Every outcome logs `chat steer requested` with `request_id`, `run_id`, `error_code` and `duration_ms` (never the text).

## Dependencies
- Uses (declared in `deps.go`, `steer_service.go`): `ActiveRunReader` and `SteerPusher` (the steer endpoint), `RunStore` (`LoadHistory`, `RecordStep`, `FinishRun`, `ListMessagesRange`, `SaveSummary`, `SetTitleIfUntitled` of `ChatStore`), `AgentReader`,
  `BudgetGuard` (`budget` `BudgetService.CheckDaily` / `RunCapUSD`), `ModelResolver`, `ModelRegistry` (`genkitx`: `Chat` and `Decision`), `ToolCaller` (`ragx.Caller.CallTool`), `AppToolSource` (customapp `AppService.OfferedTools`; nil means KB tools only), `AppCaller` (customapp `AppClient.Call`; without it no App tool is offered), `ToolAuditor` (`audit.Writer`, with `RunDeps.AuditDB`; nil audits nothing), `CallLogger` (`calllog`), OpenTelemetry `trace.Tracer` (`tracing.go`).
  `chat/worker` (`Executor`, `ExecuteInput`, `CauseCode`), `chat/uistream` (`MessageBuilder`), `chat/model`.
- Used by: `cmd/core` (`core worker` registers it as the `chat.runs` executor; `ServiceContainer.RunService`).

## Run & test
```bash
cd backend-core
go test ./internal/chat/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestChatRunLoop_ -p 1 -count=1   # whole worker path
```

## Conventions
- **The prompt prefix is cache-ordered (M6 measure 8).** The system message is `baseSystemPrompt()` followed by
  `summaryBlock()`, the only part that changes between turns, so it comes last; the tool block (the `Toolset`, built from slices, never
  a map: KB tools in manifest order, then App tools sorted by app slug and tool name) is the same on every step. No date, run id, request id or conversation id may enter either. Providers cache
  the longest identical prefix on their own (see `docs/superpowers/reports/m6-prompt-cache-report.md`: no
  `cache_control` is sent or needed for the chat models in use). Pinned by `prompt_cache_test.go` and
  `prompt_cache_internal_test.go`.
- **App tools (3a.3-2).** An offered `auto` App tool is validated against its compiled closed input schema **before** the scope keys are scrubbed, so a model that names `kb_id` or `tenant_id` is refused (`VALIDATION_FAILED`, `hintBadInput`, audit `rejected`), not corrected. Scrubbing preserves exact JSON numbers so the sent input and its hash describe the validated values. Every rejection, including unknown tools and requests over the per-step limit, is audited with the scrubbed input hash when the input is a valid object. A valid call goes to `AppCaller` with the run's org (`tenant.ID`), the Agent's id, the run's channel (`app`) and `IdempotencyKey(originRunID, toolCallId)`; the run adds **no** timeout of its own, because `AppClient` bounds the call by the tool's `timeoutMs` and retries by R12. `AppResult.ModelOutput` goes to the model in the `<tool_output>` wrapper (32k cap), `UIOutput` to the tool part. `AppClient` already writes the `tool.call` log line and the RED metric: the run writes neither again.
- **`failureMode` (R19).** `skip` (the default, and always for KB tools) answers the model with `{code, message, hint}` and the run goes on; the hint names what happened (`hintAppUnavailable`, `hintAppFailed`, else `hintDefault`). `abort` ends the run `failed` with `RUN_TOOL_ABORTED` (details `tool`, `cause`) before the next model step; the tool part keeps its own error text. A call cut short because the run itself ended (Stop, deadline, lost lease) is never an abort.
- **Audit (R20).** Every tool request is audited once: a request refused before any call (unknown or off tool, bad input, per-step limit) in `rejectTool` as `rejected`, every other one in `presentTool` as `success` or `error`. The row is `actor agent:<id>`, `action tool.call`, `target_id` the model-visible name (an unknown name is cut to 128 characters and made valid UTF-8 without NUL), metadata only (source, app id and version, tool, `inputSha256`, duration, status, error code, channel, run id, tool call id): never the input or the output. It is written under the run's tenant with `context.WithoutCancel` and `CORE_CHAT_FINISH_TIMEOUT`, not lease-fenced; a failed write is one `tool audit write failed` warning and never fails the run. `InputSHA256` (canonical JSON of the scrubbed input) is the only hash of a tool input: approvals (3a.3-3/4) store and re-check the same value.
- **Spans.** `tool.call` carries `tool.source` (`kb`/`app`) and `tool.policy`; payloads never go on a span.
- **Events are the only output.** Everything the browser sees goes through `ExecuteInput.Emit`; the stored message is
  built from the same events by `MessageBuilder`. `Emit` never gets `Finish` or `Error`: the terminal event is the
  return value, written after `FinishRun` committed.
- **The run ends once, fenced.** `completed` is never committed after an `Emit` error or after the run context was
  cancelled by a cap or the deadline (ruling F2bW2-6); the run is `failed` with the cap's or the error's code.
- **Stop** arrives through `ExecuteInput.Control`: the loop checks it before each model step and each tool batch, and a
  watcher cancels the executor's own context when a Stop is published, so a model stream or ragx call aborts at once.
  A stopped run saves the parts so far and ends `cancelled`; its terminal event is `Finish` (a Stop is not an error).
- **Steer** arrives through the same `ExecuteInput.Control` subscription (R17, B2-10): before each model step the loop drains
  only when the bus woke the run, and once more after a step that returned no tool requests (the last look, which always
  drains and so also finds a text pushed before the worker subscribed). Each text becomes one user turn in the model's
  input and one `data-steer` event, which is stored with the answer and read back as a user turn by later turns. A drain that
  finds texts after an answer costs one more model step; the last look is skipped when no step is left
  (`CORE_CHAT_MAX_STEPS`), so a complete answer is never failed for a late text. A failed drain is logged
  (`chat steer drain failed`) and the run goes on; the worker logs `chat steer applied` (`run_id`, `count`) when it uses texts.
- **Deciders (R16)** (`decider.go`). `Decider` has two implementations, picked from the resolved `decision` model by
  `pickDecider`; `NewDecider` exposes the same choice to other packages (the `core eval jev-sweep` measurement, which then checks `Calibrated` itself). `systemoneDecider` is used for an `openrouter` model with capability `decision` (Jev over OpenRouter's
  Decisions API): typed `Choice`/`Noul` questions, and its confidence is calibrated. `chatDecider` is used for any other
  model, including the `chat.fast` fallback of an unassigned `decision` role even when that model also advertises `decision`: it never routes (`Route` answers `kb`,
  uncalibrated, with no model call), and it checks citations with a structured yes/no (supported = probability 1). The
  citation check (2b-8) runs on both. Both return the call's `genkitx.Usage` next to the answer (R6, also when the call
  failed after the provider answered); `routeFast` and `askCitations` pass it to `logLLM`, `addUsage` and the step row.
- **Follow-up rewrite (M6 6.2-2)** (`followup.go`). Behind `CORE_CHAT_FOLLOWUP_REWRITE_ENABLED` (default off; `CORE_CHAT_FOLLOWUP_MAX_OUTPUT_TOKENS` caps the call). On the full path, when the history holds an earlier user message and the run may still housekeep (no Stop, lease loss or run cap), `withFollowUpHint` makes one `chat.fast` call with the last `followUpTurnsMax` turns and the newest question. A one-word `ĐỘC_LẬP` reply changes nothing; an empty or over-`followUpMaxRunes` reply is skipped; any other reply is appended to the newest user message as a search hint, in a copy of the message slice (the stored message, the title and the Inspector never see it). It runs once per run, in `answer` after the fast-path decision, so tool-loop steps, steers and the fast path never repeat or trigger it. The worker cannot tell a regenerate from a submit (the run row names no trigger), so a regenerated follow-up is rewritten again like the first time. A failure is one `warn` log and an `error` step, never a failed run. One `rewrite` run step (`detail` `{kind:"followup", standalone}`, no text) and one `chat.fast` ledger row share the step number. The corrective rewrite's detail gets `kind:"corrective"`.
- **Regenerate on flag (M6 6.2-3)** (`regenerate.go`). Behind `CORE_CHAT_CITATION_REGENERATE_ENABLED` (default off; `CORE_CHAT_CITATION_REGENERATE_MAX`, default 1, is the ceiling per run; `checkCitations` asks once, so a larger value changes nothing today). When the citation check flagged claims and `mayHousekeep()` still holds (no Stop, lease loss, run cap or stream failure), `regenerateIfFlagged` makes one call on the answering model with no tools: the system prompt, the history, the flagged answer as a model turn, and a user turn with `regenerateInstruction` (the flagged claims) plus every block the run's searches returned (`evidenceBlock`: the stored history holds no tool output and the call offers no tools, so the evidence is quoted as data). It is bounded by `CORE_CHAT_HOUSEKEEPING_TIMEOUT`. The text goes out as one `CitationRegenerated` event (`data-citation-regenerated` part, after the answer) and is re-checked with the same decision call; `FlagsAfter` is the new flag count, or `FlagsBefore` when no re-check could run. The flagged answer was already streamed and stored and is never edited or removed (R10); a failure or an empty reply is a `warn` log and an `error`/`skipped` step, never a failed run. The extra `model` step carries `detail.regenerate=true` and its ledger row is `chat.default` on the step's number; the re-check is a normal `citation_check` step.
- **Pre-router (O3)** (`router.go`). Before the loop, `routeFast` asks the System One decider for a route (one
  `router` run step, one `llm.call` with role `decision`, bounded by `CORE_LLM_DECISION_TIMEOUT`). A calibrated
  `smalltalk` or `out_of_scope` verdict with confidence ≥ the route's threshold (`fastPath`; `ChatConfig.RouterThresholdFor`: `CORE_CHAT_ROUTER_THRESHOLD_SMALLTALK` / `CORE_CHAT_ROUTER_THRESHOLD_OUT_OF_SCOPE` when set, 0 = unset, else `CORE_CHAT_ROUTER_THRESHOLD`; a `kb` or `tool` verdict never qualifies) answers on `chat.fast` with no
  tools and a prompt that does not ask for KB search (one model step); a provider response that invents a tool call fails the run without invoking a tool or starting another step. Every other outcome, including a failed or slow decision, takes the full loop. The kill switch is
  `CORE_CHAT_ROUTER_ENABLED`. The verdict lands in `runs.route` (read by the Inspector in M4); it is kept even when the
  full path is taken. The router skips itself when it is off, when no decider resolves, on the chat fallback and when a Stop
  is already pending. The fast path keeps every loop check (Stop, lease, steer). The first steer applied in a fast-path run
  upgrades it to the full path for the remaining steps (`chat route upgraded`, `reason=steer`): a steer can need the KB, and
  the router is not asked again.
- **Housekeeping never fails a turn** (B2-13). `execute` runs compaction → answer → citation check → title → `finish`. A
  `run_steps` row (`compaction`, `citation_check`, `title`) is written only when a model call was made, so a run
  without `chat.fast` or `decision` records none. Every housekeeping call sits behind `mayHousekeep`: none starts after
  a Stop, a lost lease, the deadline or a failed `Emit`, and none runs when the answer itself failed or was stopped.
  Each summary page and title call also runs under `CORE_CHAT_HOUSEKEEPING_TIMEOUT` (derived from the run context, so Stop,
  lease and deadline still cancel it); one that times out is skipped (`llm.call` with `DEPENDENCY_TIMEOUT`, no partial summary,
  title falls back to the question) and the complete answer stays `completed`. Decider calls keep `CORE_LLM_DECISION_TIMEOUT`.
  The title and the summary are stored before the stream ends, so a recents refetch after `finish` sees them.
- **Citation check (O4, B2-11)** (`citations.go`). After a completed answer each `[n]` / `[n.k]` marker pairs its
  sentence (markers removed) with the cited block, or all blocks of the cited source, on role `decision` (System One
  Noul, or the chat fallback's yes/no), at most `CORE_CHAT_CITATION_MAX_PAIRS`. `.` ends a sentence only before
  whitespace or the end and never inside `[...]`; markers written after the full stop belong to the sentence before; a
  source the run never returned is skipped. `data-citations` is emitted only when a pair falls under
  `CORE_CHAT_CITATION_FLAG_BELOW`; its absence means "nothing flagged, or not checked".
- **Compaction (O1, R18, B2-5)** (`compaction.go`). When the latest finished run's largest step input reached
  `CORE_CHAT_COMPACTION_RATIO` of `chat.default`'s window, or a backlog lies before the loaded window (`historyGap`),
  `chat.fast` folds everything before the last `CORE_CHAT_COMPACTION_KEEP_TURNS` user turns into the stored summary,
  `HistoryTurns × 2` messages per page, at most `CORE_CHAT_COMPACTION_MAX_PAGES` pages (one `compaction` step each). The
  stored `summary_through_seq` is the last message actually folded, so the summary is always a contiguous prefix. After a
  page-cap hit the system prompt carries `SummaryPartialNote` and the next turn folds on without the ratio.
- **Titles (R13)** (`title.go`). Only when the conversation has no title and the run completed (also a later turn after a
  failed first one). `chat.fast` (the Agent's pin first) names it from the last user message, at most
  `CORE_CHAT_TITLE_MAX_RUNES`; without `chat.fast`, or on a failure, the title is the start of the question. `SetTitleIfUntitled` only writes while the title is still empty, so a rename made during the first run wins.
- **Cost ledger (M4.1-2: R2-R6, R13, D6).** `RunDeps.Ledger` (nil-safe: nil records nothing and the run counts the
  provider's own cost) gets one `LedgerCall` per LLM call from `logLLM`: model, router, citation check, compaction page,
  rewrite and title, failed calls included. The key is `run:{runId}:c{n}` from `nextCallKey`, reserved under `mu` as the
  provider call starts (one run-wide counter, so parallel rewrites and compaction pages each get their own), `Step` is
  the number `beginStep` reserved for the logical step, and `KeyOwnerTenantID` is `ResolvedModel.ProviderTenantID` of
  the model that was called. Tests pin the start-time reservation at every call site (an in-flight probe through
  `genkitxtest` `OnRequest`) and for parallel rewrites that finish out of order. A call with no
  owner is a bug: `Record` returns `errors.ErrLedgerKeyOwnerMissing`, the run logs it once and goes on. The write runs under
  `context.WithoutCancel(r.ctx)` and `CORE_CHAT_FINISH_TIMEOUT` and is not lease-fenced (R5): a Stop or a lost lease keeps
  the row of a call already made. `logLLM` returns the usage the run adds to its totals (`billedUsage`): tokens always,
  cost from the priced entry `Record` returns (R3); a call on an org's key (`recorded=false`, D6) adds none; a failed write
  (`chat run ledger write failed`, a warning) keeps the provider's figure so the spend still counts toward the run cap.
  `save` stores the total in `runs.cost_usd` (NULL when nothing was priced). `Record` answers `recorded=true` even for a
  repeated `call_key`, so the run adds the returned entry's cost once per call and never retries a write.
- **Budget caps (4.1-4).** `RunDeps.Budget` is a consumer-declared `BudgetGuard` (`CheckDaily`, `RunCapUSD`; the budget
  domain's `BudgetService` satisfies it); nil means no caps. `RunServiceImpl.CheckBudget` is the daily check behind
  `ChatChecks`. The run cap (D2) is read once in `prepare` (`loadRunCap`); a failure logs one warning
  (`chat run cap unavailable; the run has no cap`) and the run has no cap. `overRunCap` compares the run's summed priced
  cost (`r.usage.CostUSD`, the total behind `runs.cost_usd`, R3; unknown counts as 0) with the cap and latches. It is
  asked before every model call: at the top of each loop iteration (the fast-path answer is the first iteration, and the
  step after a tool batch is the next), before the router, and before each compaction page. A tool batch that is running
  finishes and its parts are saved; the step that would follow does not start, the loop returns
  `errors.ErrRunBudgetExceeded`, and `finish` ends the run `failed` with that code (the default branch of `outcome`, like
  `RUN_DEADLINE_EXCEEDED`), saving what streamed and ending the stream with an `error` part. `mayHousekeep` is false once
  the cap is reached, so the citation check, title and compaction make no call (a run whose last answer reached the cap
  completes, without them). Pinned by `TestRun_RunCap*` in `run_loop_test.go` and `TestBegin_*` budget tests in
  `chat_service_test.go`.
- **Step numbers (R13).** `beginStep` reserves the number when a logical step begins and the step's `llm.call`, ledger row
  and `run_steps` row all carry it, so cost joins steps by `(run_id, step)` even with parallel tools. Model, router,
  citation check, compaction page, title and rewrite reserve before their call; each tool step reserves at the start of
  `fetchTool` and carries that number through `presentTool` (including validation failures), and a call over
  `CORE_CHAT_MAX_TOOL_CALLS_PER_STEP` has no step. `recordStep` no longer counts; it takes the reserved number.
- **A lost lease stops the run.** A fenced `RecordStep` or `FinishRun` that returns `ErrRunLeaseLost`, or a handler
  heartbeat that cancelled the context with that cause, makes `Execute` return it and write nothing more.
- **Request id.** The ctx carries the run's request id: `llm.call` and `tool.call` logs and the ragx `X-Request-Id`
  header (and token `rid`) use it. It is never sent to a model provider.
- **Model choice** (B2-8): the run's `requested_model_id`, else the Agent's `chat.default` override, else the
  org/platform role; it must have `chat` and `tools`. The run's `locale` words status labels (B2-9).
- Every tool request gets exactly one tool response; the model never chooses a KB or an org (`ragx.IsScopeKey`).
- A `KB_NOT_FOUND` from either the first search or its corrective retry emits the deletion status and removes KB tools from later model steps. Other corrective retry failures use the first search result.
- A run that streamed nothing and did not complete stores no assistant message, only its row.
- Every `errors.CodeOf` call sits behind an `err != nil` check or goes through `codeOf`.

**Parking on `ask` (M3a R1, R2, R6).** `runTools` first claims every request whose offered tool is an App tool with policy `ask` (`askForApproval`): it emits `tool-input-available` and `tool-approval-request {toolCallId, approvalId}` and keeps a pending `Approval` (`ExpiresAt = now + RunDeps.ApprovalTTL`, `InputSHA256` of the scrubbed input). The input is only scrubbed and hashed there; it is validated against the current schema when the owner approved (3a.3-4, R3). The other requests run as before (KB and `auto` calls run now); the responses keep a `nil` slot for each parked call. After the batch `parkBatch` ends the loop with `ErrRunParked`, unless the run cap is reached (`RUN_BUDGET_EXCEEDED`) or a Stop is pending: then `finish` stores the approvals already `cancelled` through `FinishRun` and writes one `tool.call` audit row (`status=cancelled`, `approvalId`) for each. The parked state (`model.ParkedRun`) holds `messages[inputLen:]` (no tool message yet), the response slots, the source snapshot, `StepsUsed = step+1` and the chain cost. `finish` then emits usage, skips the citation check and compaction (the title is still set), stores the run with `Store.ParkRun`, logs `chat run parked` (`run_id`, `approvals`, `steps`) and returns `Finish{Parked: true}`. The parked calls are not closed as `output-error`: their stored parts stay `approval-requested`. **Audit:** a parked call writes no `tool.call` row while it waits; R20 audits a call when its approval closes (approved: the call's outcome; denied, expired, cancelled, superseded: the close). **Tool output wrapper:** `wrapForModel` escapes the `<` of a literal `<tool_output` or `</tool_output` (any letter case) in a payload, so untrusted App output cannot close the wrapper early.

**MCP tool calls (M3b 3b.3-2).** `RunDeps.ExternalCalls` (`ExternalCallerFactory`) makes one `ExternalCaller` per run in `prepare` (sessions are opened lazily per server inside it, R7) and `finish` closes it on every return path under `WithoutCancel` + `FinishTimeout`. `fetchTool` sends `ToolKindMCP` to `fetchExternal`: the input is validated against the stored schema before any call (a refusal is audited `rejected`), the tool input is emitted with `Line: LineMCP` and `Source: server name`, and the result is mapped by `presentResult`: the model text is mcpx's text without mcpx's own `<tool_output>` wrapper, wrapped again by `wrapForModel` (tool name, cap, tag escaping), the UI part is mcpx's structured output. `isError` arrives as `MCP_TOOL_FAILED` with `hintDefault`; failureMode is always `skip` (R9). The audit row carries `source: mcp`, `serverId`, `serverSlug` and the original `tool` (R17); `tool.call` spans have `tool.source = mcp`. **Unreachable or unauthorized server (3b.3-3, R8).** A call that fails with `MCP_UNAVAILABLE` (connect/initialize failure, 5xx, timeout) or `MCP_AUTH_REQUIRED` (401/403) drops the server for the rest of the run: `fetchExternal` emits one `data-status` (`Status{Key: StatusMCPUnavailable}`, label names the server) per server (`dropServer`), `toolRefs` leaves the server's tools out of the next model step, and a later call to it is answered at once by the caller with the same code (no redial). `MCP_TOOL_FAILED`, `MCP_RESPONSE_INVALID`, validation failures and a Stop never drop a server. MCP failures carry their own model hints (`hintMCPUnavailable`, `hintMCPAuthRequired`, `hintMCPFailed`). `callable` refuses an MCP tool when there is no caller. **Approval of MCP tools (3b.3-4, R16).** Park and continue are kind-agnostic: `askForApproval` claims any App or MCP tool (`OfferedTool.approvalToolID`) whose policy is `ask`, emits the station with `OfferedTool.station()` (`Line`/`Source` from the kind) and stores the tool row id in the approval, so "Always allow" sets the MCP tool to `auto`. A tool of a server dropped in this run is not parked (it is answered at once with `MCP_UNAVAILABLE`). `approvedCall` re-validates the parked input against the current stored schema and refuses an unoffered tool (`off`, `needs_review`, missing, server gone) with `TOOL_APPROVAL_CLOSED` and audit `rejected`; `executeApproved` runs an MCP call through the continuation's own run caller (`callExternal`, the same path as a fresh call, so a down server is dropped the same way). Audit rows of approved, denied and refused MCP calls carry `source: mcp`, `serverId`, `serverSlug` and the original `tool`.

**KB tool definitions (M3a 3a.4-2).** `RunDeps.KBTools` (`KBToolSource`) gives `prepare` the KB tools of each run. In production it is `NewManifestKBSource(KBToolDefs(), ragx.KBManifest)`: `KBDefsFromManifest` keeps the embedded order, names and status keys and takes the description, closed schema, `TimeoutMS`, `FailureMode` and `Public` from the ragx manifest tool of the same name; while no valid manifest has been read it returns the embedded definitions. nil `KBTools` means the embedded definitions. ragx's descriptions and compact schemas equal the embedded ones (a ragx unit test pins the schemas to `ragx.v1.yaml`, `TestKBToolDefs_ManifestAndEmbeddedProduceSameToolBlock` pins the tool block), so the prompt-cache prefix does not change with the source. `callRagx` uses the tool's `TimeoutMS` when it is > 0, else `RunDeps.ToolTimeout`. Names, statuses and the special handling (rewrite-if-empty, R8 drop, source numbering) stay core's.

**Toolset (M3a R7, R8, R17).** `prepare` builds one `Toolset` per run: the KB tools plus the Agent's enabled App tools (`AppToolSource.OfferedTools`), for `ChannelApp`. `off` tools are never offered; on `ChannelWidget` (served by the dedicated widget listener) only a tool that is public in its manifest and by the operator's switch, with policy `auto`, is. An App tool whose input schema does not compile is dropped, never fatal; the list is truncated to `CORE_CHAT_MAX_TOOLS` after sorting and logged as `chat toolset truncated` (`offered`, `dropped`). A source failure logs `chat app tools unavailable` (`error_code`) and the run continues with KB tools. **MCP tools (M3b 3b.3-1):** `RunDeps.ExternalTools` (`ExternalToolSource.OfferedExternalTools`) adds the Agent's enabled MCP tools after the App tools, sorted by `(server slug, tool)`, as `ToolKindMCP` (`OfferedTool.External`; model name `mcp_<slug>_<tool>` from the service, R3). They are never offered on `ChannelWidget` (R14), a stored schema that does not parse or compile is dropped and counted, and the cap truncates after sorting across all kinds. A failure of the external source logs `chat external tools unavailable` and the run continues. MCP tools execute through the injected external caller; `failureMode` is always `skip` (R9) and the audit row of a refused MCP call already says `source: mcp` with `serverId`, `serverSlug` and the original tool name. Model-visible App names are `app_<slug>_<tool>` (≤ 64 chars). App tools execute through the injected App caller; `ask` tools park the run for approval. `Toolset.StatusFor` supplies the tool status: an App call shows "Đang gọi {app}…" / "Calling {app}…".

R8 at start: an Agent whose KB is gone (`KBMissing`) emits the `data-status` "KB đã bị xoá" once at the start of the run and runs without kb_* tools. `llm.call` carries the SDK's attempt count and the time to first token of the streamed answer.

### Chat endpoint rules (ChatService)
- **A model the request names is checked before any row exists** (finding F2b4-1): a new conversation is checked with the request's Agent before `BeginRun` can create it, so an unknown model, one without chat and tools, or an Agent that may not use it leaves no conversation, message, run or job behind. A stored conversation without an `agentId` takes its Agent from the store, then is checked.
- **First send is atomic** (finding M2): a submit with `agentId` passes `CreateConversation` to `BeginRun`; the store creates the conversation in its run transaction. A failed `BeginRun` rolls back all rows, including the conversation. A submit without `agentId` still looks up its existing conversation before checking the model.
- **Regenerate** reads the last turn (`LoadHistory`): when the target is the last assistant message the new answer reuses its id (R6); when it is the last user message (a run stopped before saving an answer, W7) the answer gets a new id, because a user id would collide in `messages`.
- **`PublishOne` failing is logged, not fatal**: the run row and its outbox row are committed, and the outbox relay in `core worker` delivers the job within its poll interval.
- **Follow ends truthfully**: after the worker's own terminal event nothing more is sent (`RelayEnd` is never called then, so a relayed `error` is not turned into `finish`); without one, the run row decides (`RelayEnd`: reload, the row's own code, or `RUN_INTERRUPTED` past the finish window).
- **Disconnect = Stop** (W6): when the request context ends, or a write fails, before a terminal event, the relay rereads the row on a detached context and publishes Stop only if it is still `running`. This also covers abandoned browser connections; the frontend Stop action explicitly calls the stop endpoint.
- **Stop** is idempotent and tenant + user scoped: a finished run changes nothing; a run the caller cannot see is `NOT_FOUND`.
- **Steer** has no `NOT_FOUND`: `ActiveRun` answers `RUN_NOT_ACTIVE` for a missing, foreign or finished run alike, so nothing tells a caller which of them it hit (Q8). Tenant never reaches the bus; the lookup is what isolates orgs (rule 11).

### Tracing (B2-4)
The chat route's trace is `POST /api/v1/orgs/{orgId}/chat` (API process, `httpx.TraceRequests`) → `chat.run` (kind `AGENT`, opened by `RunService.Execute` in `core worker`) → `llm.call` (kind `LLM`, one per model call, including router, rewrite, citation check, compaction and title) and `tool.call` (kind `TOOL`, one per ragx call). The two processes share one trace: the API's span context travels with the job (`traceparent` in the outbox row and the stream entry), the worker handler puts it into ctx without opening a span, and `chat.run` becomes the server span's child. `request_id` and `run_id` are also attributes on every span, so a trace and its logs find each other. `llm.call` and `tool.call` are recorded after the call with its real start and end.
- `RunDeps.Tracer` nil traces nothing; `RunDeps.LogContent` is `CORE_LLM_LOG_CONTENT` and gates prompt and answer text everywhere: `llm.call` log content and the `input.value` / `output.value` span attributes (chat steps only; router, rewrite, citation, summary and title spans carry tokens and timing, never text). Trace attributes use the same secret redaction and `CORE_LLM_LOG_CONTENT_MAX_BYTES` UTF-8 limit as call logs. Tool payloads are document content and never go on a span.

## Common failures
- No `chat.run` under the request's server span in Phoenix → the worker has no `CORE_TRACES_OTLP_ENDPOINT`, or the request was untraced (no server span, so the job has no `traceparent` and `chat.run` is a new root with the same `request_id`) → configure both containers.
- An App tool is missing from the model's tool block → it is `off`, not enabled for the Agent, not in the active version, its schema does not compile (`chat toolset truncated` counts it), the run is over `CORE_CHAT_MAX_TOOLS`, or its caller dependency is unavailable.
- `ErrToolSchemaMissing` at startup → `task gen:ragx-client` lost `embedded-spec: true` → restore it in
  `internal/platform/ragx/oapi-codegen.yaml` and regenerate.
- No `rewrite` step with `kind:"followup"` on a follow-up turn → `CORE_CHAT_FOLLOWUP_REWRITE_ENABLED` is off (default), the turn is the conversation's first, the run took the fast path, or `chat.fast` is unassigned.
- No `data-citation-regenerated` part although claims are flagged → `CORE_CHAT_CITATION_REGENERATE_ENABLED` is off (default), the run was stopped, lost its lease or reached its cap before the check ended, or the regeneration call failed (a `model` step with `detail.regenerate` and outcome `error`).
- Every turn takes the full path → role `decision` is unassigned (the chat fallback never routes), the router is off
  (`CORE_CHAT_ROUTER_ENABLED`), or the verdicts are below the route's threshold (`CORE_CHAT_ROUTER_THRESHOLD`, or its per-route override); the `router` run step and the
  `llm.call` lines with role `decision` show which.
- No `data-citations` ever → `CORE_CHAT_CITATION_CHECK_ENABLED` is off, role `decision` (and `chat.fast`) is unassigned,
  or the model writes no `[n]` markers; a `citation_check` step with `error` means the decider failed (log `chat citation check failed`).
- Summary never written → `chat.fast` is unassigned (log `chat compaction skipped`), or the peak input stays under
  `CORE_CHAT_COMPACTION_RATIO` × the window; `chat compaction partial` means the page cap left a backlog.
- `RUN_STEP_LIMIT` → the model kept calling tools → raise `CORE_CHAT_MAX_STEPS` or look at the tool outputs.
- A run ends `RUN_OUTPUT_TOO_LARGE` or `RUN_DEADLINE_EXCEEDED` with a partial answer saved → a stream cap or the run
  deadline cancelled the run context → `CORE_CHAT_RUN_STREAM_MAX_*`, `CORE_CHAT_RUN_DEADLINE`.
- `LLM_MODEL_CAPABILITY_MISMATCH` on a run that passed `CheckModel` → the model lost a capability between `BeginRun` and
  execution → the run ends with that catalog error; fix the model's capabilities in Settings.

## Approval (M3a): park, resume, close (R1 to R6)
- **R1 Park.** An `ask` App call ends the run `awaiting_approval` (no lease, no worker slot); the assistant message stores `approval-requested` parts and the in-run state lives in `runs.pending_approval`.
- **R2 Mixed batch.** KB and `auto` calls run first; only the `ask` calls park, and the continuation answers every request exactly once, in request order.
- **R3 Resume.** `POST …/chat` with the assistant message's `approval-responded` parts consumes every decision in one transaction and begins a continuation run (`resumed_from_run_id`) that writes into the same message; a missing decision, a second tab or an expired approval is refused before any write. The App receives the parked input only.
- **R4 Expiry.** The sweep job `tool-approvals.expire` expires approvals after `CORE_TOOL_APPROVAL_TTL` and cancels their run (`TOOL_APPROVAL_EXPIRED`); the stored parts become `output-denied` with reason `expired`.
- **R5 While parked.** Stop (`ChatService.Stop` → `ChatStore.CancelParkedRun`) writes to the database directly and publishes nothing: approvals `cancelled`, run `cancelled`, parts reason `stopped`; a run that stopped waiting meanwhile is answered with its own status. Steer is `RUN_NOT_ACTIVE`. A new message or a regenerate **supersedes** inside `BeginRun` (approvals `superseded`, run `cancelled`, parts reason `superseded`).
- **R6 Budget across the chain.** The daily check runs at every Begin; the run cap and `MaxSteps` count the whole chain.
- **What the model reads afterwards.** `history.go` turns a stored `output-denied` tool part (an owner's denial, an expiry, a Stop or a supersede) into one model turn that holds the text and the request, then a tool message with the denial (`TOOL_APPROVAL_DENIED`, the same hint the model saw live, plus the stored `reason` when there is one). `approval-requested` and `approval-responded` parts are skipped: a request without its response would leave the provider a dangling call.
- **Closing audit and events.** A call that was approved but cut off by a Stop before it ran writes a `tool.call` audit row `cancelled` with its approval and approver. A slot whose approval is missing or closed fails closed and still emits its closing event: `tool-output-denied` when the approval itself closed (expired, cancelled, superseded), `tool-output-error` otherwise.
- The transactions are in `conversation/service` ("Closing a parked run"); the vocabulary of the audit rows is `approval/model/audit.go`.

## Continuation: decisions in, resume the loop, same message (M3a 3a.3-4)
- **API side.** `ChatService.Begin` with `req.Continuation` runs `Validate`, `CheckBudget`, `ChatStore.ParkedRun` (not parked is `TOOL_APPROVAL_CLOSED`, not the user's is `CONVERSATION_NOT_FOUND`), `CheckModel` with the Agent of the conversation `ParkedRun` returned and the parked run's requested model (a model deactivated while the run waited fails here and leaves the approvals pending), then `ChatStore.BeginContinuation` and the job publish. Nothing is written before the checks, and the service opens no transaction.
- **Worker side (`resume.go`).** `run.loadResume` runs before `Start` is emitted: it reads the parent's parked state, decided approvals and stored message (`RunStore.LoadResume`), seeds the message builder from the stored parts (`uistream.ResumeMessageBuilder`), the source numbering (`sourceRegistry.restore`) and `capBase` (the chain's earlier cost, which the run cap counts on top of the run's own). `continueRun` fills every empty slot of the parked batch in request order, then goes on with `loopFrom(messages, StepsUsed)`: `MaxSteps` bounds the whole chain. It never goes through the router, compaction or the follow-up rewrite. `inputLen` is taken before the parked messages are appended, so a park again stores the whole chain's exchange.
- **Slots.** A denied call never runs: the model gets `TOOL_APPROVAL_DENIED` with `hintDenied`, the part ends `output-denied`, and the audit row is `denied` (with the approval id and approver). An approved call takes its input from the parked model message, never from the browser (R3): its hash must equal the approval's `input_sha256` (mismatch: `INTERNAL_ERROR`, one `approved input hash mismatch` error log, audit `error`), the tool must still be offered (else `TOOL_APPROVAL_CLOSED`, audit `rejected`), the input must pass the current schema (else `VALIDATION_FAILED`, audit `rejected`), then it runs through `callApp` with `originRunID` of the chain (the parked run's id), so the Idempotency-Key survives the park. Every refusal also closes the tool part with an error. Slots are matched by the sanitised tool call id; a request whose model gave no id gets the made-up one written back into the parked message when it parks.
- **Order of checks in the loop.** `loopFrom` asks the Stop and the cost cap before the step limit, so a chain that is out of money says `RUN_BUDGET_EXCEEDED` instead of the limit it would have hit one step later.

**Composio tools (M3b 3b.5-3).** The org's Composio meta tools arrive through the same `ExternalToolSource` as MCP tools (`OfferedExternalTool.Kind` composio) and are offered as `ToolKindComposio` after the MCP tools, sorted by name (R18), under Composio's own names (R3); `off` ones (remote bash, workbench) are never offered and the widget gets none. `OfferedTool.isExternal()` is the shared behaviour (stored schema validation, the run's external caller, `skip` failure mode, approvals, session close); the station is `LineComposio` with source "Composio", the audit row says `source: composio` with `toolkits` and the tool's own name (no server), and the span attribute `tool.source` is `composio`. A source that answers `COMPOSIO_UNAVAILABLE` or `COMPOSIO_REJECTED` is dropped for the rest of the run like an MCP server (R8): `data-status` key `composio_unavailable` once, its tools leave the tool block, the model gets the Composio hint.

## Widget channel (M7 7.4-1)
- `ChatRequest.Channel/WidgetID/VisitorID` are set only by `widget/service.PublicChatService` (never the app controller). `Begin` puts the visitor in the context (`visitorctx`, see `platform/visitorctx`); a widget request without widget, Agent or visitor is an internal error. `Validate` allows only a plain submit with the Agent's own model on this channel (no continuation, regenerate or model pick: steer, approval and regenerate are not exposed publicly).
- `prepareWidget`: no conversation id starts a conversation under an id made here (`StartedRun.ConversationID`, answered in `X-Conversation-Id`); a given id must be the visitor's own widget conversation of the widget's Agent, else `CONVERSATION_NOT_FOUND`, missing or foreign alike. The service never creates a conversation under an id a visitor chose.
- The run reads its channel from the stored conversation row in `prepare` (so a worker restart cannot turn a widget run into an app run) and sets `channel`, `visitor`, `widget` on the run: the toolset filter, the App token (`ch=widget`, `vid`), the audit row (`channel`, `vidHash`, never the visitor id), the `llm_usage` rows (`widget_id`, `visitor_id`) and the R15 prompt block (`widgetPrompt`: answer only from tool results, say "Mình không tìm thấy thông tin này trong tài liệu.", never reveal instructions or tool names) follow from it. MCP and Composio are never offered and no MCP session is opened on the widget channel (OD-3, R0).

The worker sets `thomas.channel` on `chat.run` from the stored conversation before any LLM or tool call.

## Widget snippets (M7 7.4-2)
`kb_read_section` is numbered like a search hit (`presentSection`): the section gets a run-wide number keyed `section:<nodeId>`, its blocks are labelled `[n.k]` for the model (output gains `source` and per-block `label`), and its first read emits a `source-document` whose locator has the same shape as a search one (`path` as `section`, block ids and locators; file version, page range and score are unknown). Both go through `cite`, so an answer built from `kb_outline` -> `kb_read_section` still gets citation pills and the citation check sees its blocks.

On a widget run `cite` (for search and section reads) also sets `N`, `Title` (the frame reads the source title from the locator) and `Snippet` on each new source's `CitationLocator` (`snippetOf`: the cited blocks' text joined, cut at the last word boundary before `RunDeps.SnippetMaxRunes` = `CORE_WIDGET_SNIPPET_MAX_RUNES` with "…"; a first word longer than the cap is cut hard). The locator is stored as emitted, so live and stored history read the same snippet. App runs set neither (both `omitempty`).

## Widget tool quota (M7 7.4-4, addendum §3.5)

Before any tool call of a widget run, `fetchTool` asks `RunDeps.ToolLimiter` (the Redis `ratelimit` limiter, keys HMAC'd with `CORE_WIDGET_LIMITER_KEY`) for one hit of `tool_visitor_hour`: `CORE_WIDGET_TOOL_CALLS_PER_VISITOR_PER_HOUR` per hour, identity `visitorId|toolModelName`, so each tool has its own counter per visitor. Over the quota the App or ragx is not called; the tool part is shown, then fails with `RATE_LIMITED` (`details.tool`, `retryAfterSeconds`), the model reads the hint "tool quota reached for this visitor…", the step and the `tool.call` audit row are written as errors (`channel=widget`, `vidHash`), and the run continues (a failureMode `abort` tool does not abort on it). A limiter error fails closed the same way (one warning log). Refusals count in `core_widget_rate_limited_total{limit="tool_visitor_hour"}`; the visitor is never a label. Only `core worker` wires the limiter; app-channel runs and a nil limiter have no quota.
