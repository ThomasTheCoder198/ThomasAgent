# Eval controller

## Purpose
HTTP handlers of the Run Inspector's "Thêm vào eval dataset" button: add, list and delete the caller's eval candidates. Handlers read the request, call `CandidateService` and write a DTO; they never touch a repository.

## Entry points
- `candidate_controller.go`: `HandleAddCandidate` (`AddPath`; 201 new, 200 repeat, malformed run id `NOT_FOUND`), `HandleListCandidates` (`ListPath`, cursor page), `HandleDeleteCandidate` (`DeletePath`, 204). `cmd/core` mounts them in `registerOrgRoutes`, behind `RequireSession` and `RequireOrg`.

## Dependencies
- Uses: `eval/service`, `eval/dto`, `auth/middleware` (session user), `platform/pagination` (cursor and limit validation), `platform/httpx`, `platform/config`
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
go test ./tests/integration -p 1 -count=1 -run 'TestCandidates|TestAdd'
```

## Conventions
See `../README.md` and AGENTS.md rules 13 and 14. The body accepts `label` and `note` only (unknown fields are 400): content is read from the stored conversation.

## Paging
`HandleListCandidates` parses `cursor` + `limit` with `platform/pagination` (bounds `CORE_CONVERSATION_PAGE_*`).
