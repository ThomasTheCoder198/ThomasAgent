# Approval service

## Purpose
The cross-tenant expiry sweep for approvals nobody decided (`ApprovalService.ExpireDue`), over the consumer-declared port `ParkedRunExpirer`. It opens no transaction: closing a parked run is one `ChatStore` transaction.

## Entry points
- `ParkedRunExpirer`, `ApprovalService` — declared now; `ExpireDue` is implemented with the sweep job in 3a.3-5.

## Dependencies
- Uses: `uuid`.
- Used by: `cmd/core` (the periodic job, 3a.3-5).

## Run & test
```bash
cd backend-core && go build ./internal/approval/...
```
