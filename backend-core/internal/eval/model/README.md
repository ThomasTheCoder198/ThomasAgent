# Eval model

## Purpose
Domain types and rules of `core eval`: the golden item (schema v2) and its loader rules, the quote normaliser, `Turn`, `Estimate`, the e2e `Report` envelope, the setup types, and the eval candidate (`Candidate`, `CandidateInput`, `CandidateSource`, `CandidateCursor`, `ExportLine`).

## Entry points
- `item.go` (`ParseSet`, `Normalize`, `WarmupTurns`), `turn.go`, `estimate.go`, `report.go`, `setup.go`, `candidate.go` (labels, `ValidLabel`, `NewExportLine`), `Item.SuitsFastPath` (A1 and A4 need no retrieval), `JudgeKeyPrefix` (judge ledger call keys), `sweep.go` (`SweepResult`, `RoutePoint`, `CitationAgreement`, `SweepReport`, `CitationFlagGrid`)

## Dependencies
- Uses: standard library, `golang.org/x/text/unicode/norm`, `google/uuid`
- Used by: `eval/service`, `eval/client`, `eval/util`

## Run & test
```bash
cd backend-core
go test ./internal/eval/model -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
