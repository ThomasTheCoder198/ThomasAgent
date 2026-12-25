# Eval repository

## Purpose
SQL of `core eval`: the judge spend one eval run wrote to the ledger, and the `eval_candidates` rows of the Inspector button. The tenant is always the one in ctx; candidate statements also take the user (`Insert` is idempotent on tenant, user and run).

## Entry points
- `JudgeSpendRepo` / `NewJudgeSpendRepo` (`judge_spend_repository.go`)
- `CandidateRepo` / `NewCandidateRepo` (`candidate_repository.go`: `Insert`, `List` keyset on `(created_at, id)`, `ListForExport` for the operator export, `Delete`)

## Dependencies
- Uses: `platform/postgres`, `platform/tenant`, `eval/model` (candidates, `JudgeKeyPrefix`), `llmprovider/model` (`RoleEvalJudge`)
- Used by: `eval/service` (the runner's `JudgeSpendReader`, `CandidateService`, `CandidateExporter`), `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/eval/repository -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
