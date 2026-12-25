# Auth middleware

## Purpose
Gin middleware that guards routes: browser sessions with CSRF.

## Entry points
- `RequireSession`, `UserFromContext`, `UserIDFromContext`, `AuditActorFromContext` (the `Event.Actor` of a write a user or a job can make), `WithUser` (`session_middleware.go`)

## Dependencies
- Uses: `auth/service`, `auth/util`, `platform/httpx`, `platform/tenant`, `platform/actor`, `platform/audit`
- Used by: `cmd/core/routes.go`, `auth/controller`, and every controller or service that reads the signed-in user

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/middleware -count=1
```

## Conventions
A stale session cookie gets both cookies cleared in the 401.
`WithUser` carries the authenticated user to downstream services and test contexts; conversation ownership reads it from context.

`RequireSession` sets the audit actor `user:<uuid>` with `platform/actor.WithActor` after authentication (plan RBAC D6); `platform/audit.Record` writes it. Group order after it, and what each step refuses, is in `internal/membership/middleware/README.md`.
