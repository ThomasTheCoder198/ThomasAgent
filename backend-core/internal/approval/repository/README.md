# Approval repository

## Purpose
SQL for the `approvals` table (`ApprovalRepo`): insert, read, record the owner's decisions, close and expire. It does not decide anything: callers pass the transaction (`postgres.DBTX`) and own the lock order (conversation, run, approvals, tools).

## Entry points
- `NewApprovalRepo` / `ApprovalRepo` — see the README of `internal/approval` for the rules each method keeps.

## Dependencies
- Uses: `platform/postgres`, `platform/tenant`, `approval/model`.
- Used by: `conversation/service.ChatStore`.

## Run & test
```bash
cd backend-core
go test ./tests/integration -run TestApprovalRepo -count=1 -p 1   # Docker needed (testcontainers)
```
