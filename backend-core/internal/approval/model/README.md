# Approval model

## Purpose
Types of the approval domain: `Approval` (one parked `ask` call and its decision), `Decision` (the owner's answer to one approval), `ExpiryCandidate` (a run with a due approval, with its tenant and conversation owner), `Status` and `NewApprovalID`. No I/O.

## Entry points
- `Approval.InputSHA256` — hash of the input the run parked with; the call that finally runs must carry the same one.
- `NewApprovalID` — `appr_` + 32 hex characters; it is the id on the wire.

## Dependencies
- Uses: the standard library and `uuid`.
- Used by: `approval/repository`, `conversation/service`, `chat/service`.

## Run & test
```bash
cd backend-core && go test ./internal/approval/model -count=1
```
- `AuditSourceComposio` and `AuditMetaToolkits` (3b.5-3): the `source` and the org's toolkits of a Composio call's audit row.
