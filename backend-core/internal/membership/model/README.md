# Membership model

## Purpose
Domain types of members and invitations: effective status, locale rule, the invite-email stream name and payload. No I/O.

## Entry points
- `Member`, `EffectiveStatus`, `NormalizeLocale`, `StreamInviteEmail`, `InviteEmailPayload` (`member.go`)
- `InviteMailContext`, `InviteEmailData`, `InviteEmailTemplate` (`invite_email.go`, implementing `mailer.Template[InviteEmailData]`)

## Dependencies
- Uses: see the domain README (`internal/membership/README.md`)
- Used by: the other membership layers and `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/membership/model -count=1
```

## Conventions
Layering and delegation rules are described in `internal/membership/README.md`.
