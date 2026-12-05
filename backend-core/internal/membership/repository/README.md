# Membership repository

## Purpose
SQL of `org_members`: org-scoped CRUD and the cross-tenant system entry points. SQL only.

## Entry points
- `MemberRepo` / `NewMemberRepo(db)` (`member_repository.go`); works on a pool or a transaction

## Dependencies
- Uses: see the domain README (`internal/membership/README.md`)
- Used by: the other membership layers and `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestMembers_ -p 1
```

## Conventions
Layering and delegation rules are described in `internal/membership/README.md`.
