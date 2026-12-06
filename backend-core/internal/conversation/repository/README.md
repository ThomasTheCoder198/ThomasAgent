# Conversation repository

## Purpose
SQL for the `conversations`, `messages`, `runs` and `run_steps` tables. Every method takes the pool or a service transaction and scopes conversation rows by the tenant and authenticated user in ctx. Conversation insertion derives its owner from ctx and refuses a conflicting supplied owner.
The system-only `PurgeInactiveAcrossTenants` deletes a bounded batch of inactive conversations while skipping rows with a running run. Child rows cascade with each deletion.

## Entry points
- `ConversationRepo` (`conversation_repository.go`): `InsertConversationIfAbsent` inserts under the tenant and user in context and tolerates a concurrent first send; the service then locks the winning row and checks its owner and Agent. `ListPage` returns up to `limit+1` rows so the caller can tell a next page exists.
- `MessageRepo` (`message_repository.go`): `ListLatest`, `ListAll` and `ListRange` return oldest first.
- `RunRepo` (`run_repository.go`): `ExpireStale` fails a `running` row after its deadline plus the configured finish window (`RUN_DEADLINE_EXCEEDED`), or earlier when its lease lapses (`RUN_INTERRUPTED`); a live lease remains valid through the finish window. `PeakInputTokens` is the largest `input_tokens` of a `model` step in the conversation's latest finished run (0 when none), the input of M2b's compaction trigger; `LatestRun` is the newest run of a conversation (for `lastRun`). `ListSteps` reads a tenant's steps ordered by step and returns `{}` detail for legacy rows.
- Lease-fenced run writes (amendment W5), all compared with the database `now()`: `ClaimRun` (fresh token per attempt, tenant and conversation owner checked), `ClaimState` (explains a refused claim), `RenewLease`, `InsertFencedStep` (holds the run row `FOR UPDATE` for the statement), `ParkFencedRun` (the same fence, status `awaiting_approval` and `pending_approval` written), `FinishFencedRun` (also clears the lease and writes `cost_usd`; `runs.cost_usd` is read back as `Run.CostUSD`) and `FailRun` (the interrupted / queued-past-deadline transition; `onlyIfExpired` also needs a lapsed lease). They return `ok=false` when no row matched; the service turns that into `RUN_LEASE_LOST`.

## Dependencies
- Uses: `conversation/model`, `platform/postgres`, `platform/tenant`, `auth/middleware`
- Used by: the conversation service and chat store; `RunRepo.GetRun`, `ListSteps` and `ConversationRepo.GetConversation` also back the run inspector (`internal/inspector`)

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run "TestChatRepositories|TestChatMigration|TestRunLease_" -p 1 -count=1
```

## Conventions
Every insert selects its parent row under the tenant in ctx, so a child can never attach to another org's parent: `InsertConversation` answers `AGENT_NOT_FOUND` for a foreign agent, `InsertMessage` and `InsertRun` answer `CONVERSATION_NOT_FOUND` for a foreign conversation, and `InsertStep` answers `RUN_NOT_ACTIVE` for a foreign run. The composite foreign keys `(parent_id, tenant_id)` of the migration make the database refuse the same writes. A missing or foreign conversation is `CONVERSATION_NOT_FOUND`; a missing or foreign run is `RUN_NOT_ACTIVE`. A repeated message id in one conversation is `CONFLICT` on `id`. A second `running` run is `RUN_ALREADY_ACTIVE`, recognised by the constraint name `uq_runs_one_active`.

## Approval chain (M3a R1)
- `RunRepo`: `FindParkedRun` (the run waiting on an assistant message; `forUpdate` holds it), `ParkedState`, `MarkResumed` (`awaiting_approval` to `resumed`), `ClearParkedState`, `ResumedBy` (the run that continues a run, for the Inspector). `InsertRun` writes `resumed_from_run_id`. `FailRun` and `ExpireStale` clear the parent's `pending_approval` in the statement that ends a continuation and still return the count of runs they ended.
- `RunRepo` (closing a parked run, 3a.3-5): `LockParkedRun` (the run's row `FOR UPDATE` while it is still `awaiting_approval`; ok=false when a consume, a Stop, the sweep or a supersede got there first), `CancelParked` (the run becomes `cancelled`, optionally with an error code, parked state dropped, `finished_at` kept; a run that is not parked is `RUN_NOT_ACTIVE`) and `SupersedeParked` (cancels every parked run of a conversation in one statement and returns `id, assistant_message_id`).
- `MessageRepo`: `Get`, `UpdateMessage` (replaces parts and metadata and must change exactly one row) and `ListLatestExcept` (the latest messages without one id, excluded in SQL so the window keeps its size).


## FB-1b collections
`MessageRepo.ListPage` reads limit+1 requested rows by `(seq DESC,id DESC)`, bounded in SQL and scoped to the context tenant. Callers prove conversation user/visitor ownership before reading. Runtime history readers are unchanged.

## Retention
The generic cross-tenant purge selects only `channel=app`. `NewWidgetRetentionRepo` deletes inactive widget conversations under the context tenant and widget id in bounded batches, skipping running conversations.

## Owners (M7 7.4-1)
A conversation has one owner: a user (`user_id`) or a widget visitor (`visitor_id`, channel `widget`). `ownerOf(ctx)` picks the visitor when `platform/visitorctx` has one, else the signed-in user; every owner-scoped statement (`GetConversation`, `GetConversationForUpdate`, title, summary, touch, delete, `ClaimRun`) uses `ownerPredicate` with the owner key as `$3`, so neither owner can reach the other's rows. Inserts take the owner from ctx, never from the row. `ListPage` stays app-only. `RunRepo.CountVisitorRuns` locks the visitor row and counts the visitor's live runs (R8, one running run).
For channel `mcp` the owner is the MCP key (`mcp_key_id`): `ownerOf` checks `platform/mcpcaller` first, then the visitor, then the user, and `ownerPredicate` also matches `mcp_key_id::text = $3`. `RunRepo.CountKeyRuns` locks the key row in `agent_mcp_keys` (`FOR UPDATE`, own statement) and counts the key's live runs; a missing key is `MCP_KEY_NOT_FOUND`.

The visitor row lock and live-run count use separate SQL statements in the BeginRun transaction, so a request waiting for the lock counts from a fresh snapshot after the preceding run commits.


## Organization restore window (2026-11-14)

App/widget retention excludes soft-deleted organizations; the organization DELETE fence also protects in-flight deletes until purge starts.

## Reading beyond the owner (RBAC B5)

`GetReadable(id, includeOthers)`: without the flag it is `GetConversation`; with it, the tenant's conversations that are not the platform admin's, plus the caller's own. The exclusion is `NOT EXISTS (SELECT 1 FROM users … kind = $admin)`: an inner join or `kind <>` would drop widget and MCP rows (NULL `user_id`). `ListPage(…, scope)`: `ScopeOwn` is the caller's own app conversations; `ScopeReadable` is every channel but the admin's, plus the caller's own. The service picks the scope from the principal (F1). `DeleteConversation(…, includeOthers)` uses the same predicate. `Creators` names users by id for the read-only label. `GetConversationForUpdate` and every other write stay owner-only.

A widget request's owner key is `<visitor id>:<page session id>`, and `ownerPredicate` matches it against `visitor_id || ':' || widget_session_id`, so a visitor reaches only the conversations of its current page session; NULL (rows from before page sessions) never matches. A worker has no session in its context and keys by the plain visitor id (the run was authorized at begin).
