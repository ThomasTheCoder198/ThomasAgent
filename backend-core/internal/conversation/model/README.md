# Conversation model

## Purpose
Domain types of conversations, messages, runs and run steps, plus the paging types of the conversation list. No I/O.

## Entry points
- `Conversation`, `Message`, `History`, `ConversationSummary`, `ConversationDetail`, `Scope`, `Page`, `PageMeta` (`conversation.go`)
- `Run` (with `RequestID`, `RequestedModelID`, `Locale`, `CostUSD`: the run's priced LLM spend, nil when nothing was priced), `RunStep`, `RunStatus*`, `StepKind*`, `StepOutcome*` (`run.go`)
- `Lease`, `ClaimResult*`, `BeginRunInput`, `Trigger*`, `RunSummary`, `ChatRunJob`, `StreamChatRuns` (`run.go`): the run lease and the job that carries a run to the worker. They live here, not in `chat`, so `conversation/service` (BeginRun) and `chat/worker` share them without an import cycle.
- `MessagesPerTurn` (what a history window of N turns holds) and `HideUnseen` (another user's run or conversation reads as `NOT_FOUND`).
- `BeginRunInput.CreateConversation` asks the store to create a first conversation in the run transaction; the tenant and authenticated user still come from context.
- `ConversationDetail.LastRun` is the latest run as a `RunSummary` (nil when none); `RunSummary.CostUSD` is nil for an open run or when nothing was priced, never 0 for unknown.

## Dependencies
- Uses: `approval/model`, `internal/errors`, `github.com/google/uuid`
- Used by: `conversation/repository` and the later conversation layers

## Run & test
```bash
cd backend-core
go build ./internal/conversation/...
```

## Conventions
`Message.Parts` and `Metadata` are raw JSON, stored and returned verbatim. The status, kind and outcome values mirror the CHECK constraints of migration `20261017000001`.

## Continuation (M3a)
`BeginContinuationInput` resumes a parked run from the owner's decisions; `ResumeState` is what a continuation's worker reads (parked state, decided approvals, the stored message); `RespondApprovalParts` rewrites the `approval-requested` parts of a parked message to `approval-responded` once their approvals are consumed (numbers are kept exactly as stored). `CloseApprovalParts(parts, reason)` is its counterpart for an approval that closed without an answer: each `approval-requested` part becomes `output-denied` with `approval.approved=false` and `approval.reason`, one of `CloseReasonExpired`, `CloseReasonStopped`, `CloseReasonSuperseded`; every other part passes through untouched. It lives here because `ChatStore` calls it inside its transactions and `conversation` must not import `chat/uistream`. `SupersededRun` is a parked run a new message cut off.
