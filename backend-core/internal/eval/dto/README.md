# Eval dto

## Purpose
JSON request and response types of the eval candidate routes. They mirror `AddEvalCandidateRequest`, `EvalCandidate` and `EvalCandidateItem` in `contracts/openapi/core.v1.yaml`.

## Entry points
- `candidate.go`: `AddCandidateRequest`, `CandidateResponse`, `CandidateItemResponse`

## Dependencies
- Uses: `eval/model`
- Used by: `eval/controller`

## Run & test
```bash
cd backend-core
go build ./internal/eval/...
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14.
