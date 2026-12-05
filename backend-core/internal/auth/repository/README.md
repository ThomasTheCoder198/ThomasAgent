# Auth repository

## Purpose
SQL for users and sessions. A user is a platform admin (password) or a member (Google, no password). Pure data access: no business rules and no transactions of its own.

## Entry points
- `UserRepo`, `NewUserRepo` (`user_repository.go`)
- `SessionRepo`, `NewSessionRepo` (`session_repository.go`)

## Dependencies
- Uses: `auth/model`, `platform/postgres`, `platform/tenant`
- Used by: `auth/service`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/repository -count=1
```

## Conventions
`CountAdmins` counts platform admins only, so members never block the owner bootstrap. `CreateUser` inserts a `platform_admin` (the only kind with a password); `InsertMember` inserts a password-less `member`, with an empty `googleSub` stored as NULL until the first Google sign-in. `FindUserByEmail` returns an empty hash for members. `FindUserByGoogleSubAcrossTenants` is the Google sign-in entry point: it takes only the verified `sub`, never a client tenant. `BindGoogleSub` binds the sub of a member whose `google_sub` is NULL and answers `ErrConflict` for a bound member, a taken sub or an admin.

Every method is scoped to the tenant in ctx, except `FindSessionAcrossTenants` (authentication) and `PurgeExpiredSessionsAcrossTenants` (purge job).
