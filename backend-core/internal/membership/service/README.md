# Membership service

## Purpose
Membership rules: invite, update, remove, resend, delegation, audit, outbox enqueue.

## Entry points
- `MemberService` / `NewMemberService(params)` (`member_service.go`), `Principal` and `PrincipalReader` (`principal.go`)
- `NewInviteEmailSource(db, newRepo, publicWebURL)` (`invite_email_source.go`) — `mailer.Source` adapter for `members.invite-email`.

## Dependencies
- Uses: see the domain README (`internal/membership/README.md`)
- Used by: the other membership layers and `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/membership/service -count=1
```

## Conventions
Layering and delegation rules are described in `internal/membership/README.md`.
