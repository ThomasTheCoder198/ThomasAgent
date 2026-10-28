# Eval repository

## Purpose
SQL of `core eval`: the judge spend one eval run wrote to the ledger, tenant from ctx.

## Entry points
- `JudgeSpendRepo` / `NewJudgeSpendRepo` (`judge_spend_repository.go`)

## Dependencies
- Uses: `platform/postgres`, `platform/tenant`
- Used by: `eval/service` (through the runner's `JudgeSpendReader`)

## Run & test
```bash
cd backend-core
go test ./internal/eval/repository -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
