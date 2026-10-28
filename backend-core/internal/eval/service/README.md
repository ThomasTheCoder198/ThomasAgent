# Eval service

## Purpose
Business rules of `core eval`: the runner (estimate, gate, loop, metrics, report), the judge, the estimator, the setup resume logic and the read-only budget gate.

Setup retries an existing failed file by id and never uploads a duplicate. A missing source or citation scores zero on the applicable judge metric, keeping paired item IDs stable. An unused fast route reports zero precision with `n: 0` so the set-level score remains finite. Budget-stopped reports use the comparator-rejected `e2e-incomplete` kind.

An opt-in `RunInput.CitationPairsOut` collects cited pairs from scored A2/A6 turns after the report is built; the CLI writes them outside the content-free report for the Jev citation sweep.

## Entry points
- `jev_sweep_service.go` (`JevSweepService`: `Sweep` routes each item once and evaluates all thresholds offline; `CitationAgreement` compares Jev with the judge per pair; both gate and ledger every Jev call and return nothing on a refusal), `runner_service.go`, `runner_loop.go`, `judge_jobs.go`, `metrics.go`, `report_builder.go`, `judge_service.go`, `estimator.go`, `setup_service.go`, `budget_gate.go`

## Dependencies
- Uses: `chat/service` (decider types), `eval/model`, `eval/repository` (judge spend), `usage/service` (ledger record, price lookup), `budget/model`, `llmprovider/model`, `platform/config`
- Used by: `cmd/core` (eval command)

## Run & test
```bash
cd backend-core
go test ./internal/eval/service -count=1
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
