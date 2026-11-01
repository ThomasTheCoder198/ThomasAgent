# Approvals

## Purpose
Owns the approval of tool calls (M3a, spec §7.1–7.3): a run that wants to call an `ask` App tool parks (`runs.status = awaiting_approval`) and each such call gets one `approvals` row that waits for the owner's decision. This domain holds the rows' types and SQL. It does not open transactions or decide when a run parks: every write to a parked run, its approvals or its message is one `conversation/service.ChatStore` transaction (`ParkRun` today; the continuation, Stop, supersede and expiry follow in 3a.3-4 and 3a.3-5), and the loop that parks is `chat/service`.

## Entry points
- `model/approval.go` — `Approval`, `Decision`, `ExpiryCandidate`, `Status` (`pending`, `approved`, `denied`, `expired`, `cancelled`, `superseded`) and `NewApprovalID` (`appr_` + a v4 uuid without dashes).
- `repository/approval_repository.go` — `ApprovalRepo`: `InsertAll`, `ForRun`, `ConsumeAll`, `CloseAll`, `ExpireForRun`, `ExpiryCandidates`. All six are implemented and tested against Postgres here; the later tasks only call them.
- `service/approval_service.go` — the consumer-declared port `ParkedRunExpirer` and `ApprovalService.ExpireDue`, the sweep (implemented with the sweep job in 3a.3-5).

## Dependencies
- Uses: `platform/postgres` (`DBTX`), `platform/tenant`.
- Used by: `conversation/service` (`ChatStore`), `chat/service` (builds the pending rows), `cmd/core` (wiring).

## Run & test
```bash
cd backend-core
go test ./internal/approval/... -count=1
# repository and migration tests need Docker (testcontainers); set DOCKER_HOST, TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE and TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestApprovalRepo|TestApprovalMigration|TestChatPark|TestChatStore_ParkRun' -count=1 -p 1
```

## Conventions
- Every query filters `tenant_id` from ctx, except `ExpiryCandidates`: a plain cross-tenant read with no row lock (one row per run with a due approval, joined to the conversation for its owner). The close that follows is guarded by the run lock (R4).
- `ConsumeAll`, `CloseAll` and `ExpireForRun` all carry `status = 'pending'` in their `WHERE` and return only the rows they changed, so a row another path closed is never rewritten and callers close parts and audit exactly for those rows. `ConsumeAll` also needs `expires_at > now()` and an approval id that belongs to the decision's tool call; `always` is kept only on an approval.
- **Audit (R20) is written when an approval closes, not when it is created.** A pending row writes no audit row. **Follow-up for M3b:** M3a adds no purge for `tool.call` audit rows (one per `kb_search` is the largest volume); a retention job, or reusing the conversation purge for the `tool.call` rows of purged runs, is open.
- Approvals cascade with their run and their conversation; deleting a tool only clears `approvals.tool_id`.

## Common failures
- `approvals` insert fails with an FK error → the run or the conversation belongs to another tenant than the ctx (`fk_approvals_run`, `fk_approvals_conversation` pin tenancy).
- `ConsumeAll` returns fewer rows than decisions → an id is unknown, belongs to another tool call, was already decided, or is past its `expires_at`; the caller maps that to `TOOL_APPROVAL_CLOSED`.

`ForRun` is a lookup, never an ordering: its rows share one `created_at`, so it orders by call id, not by request order. The continuation (`ChatStore.BeginContinuation`, `run.loadResume`) matches approvals to the parked batch by tool call id.
