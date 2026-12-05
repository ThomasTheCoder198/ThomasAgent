# Membership dto

## Purpose
JSON request and response types of the members API.

## Entry points
- `InviteRequest`, `UpdateRequest`, `ResendRequest`, `MemberResponse` (`member_dto.go`)

## Dependencies
- Uses: see the domain README (`internal/membership/README.md`)
- Used by: the other membership layers and `cmd/core`

## Run & test
```bash
cd backend-core
go build ./internal/membership/dto
```

## Conventions
Layering and delegation rules are described in `internal/membership/README.md`.
