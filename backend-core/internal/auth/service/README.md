# Auth service

## Purpose
Business rules of login: owner bootstrap, password checks, session issue/authenticate/logout and purge. Owns transactions.

## Entry points
- `AuthService`, `NewAuthService` (`auth_service.go`)
- `WithGoogleLogin`, `GoogleLoginDeps`, `StartGoogleLogin`, `CompleteGoogleLogin`, `GoogleLoginEnabled` (`google_login_service.go`): member sign-in behind the consumer-declared ports `GoogleSignIn`, `LoginStateStore`, `LoginMemberships`, `LoginRecorder`
- `passwordHasher`: Argon2id under a concurrency budget with a timing decoy (`password_hasher.go`)
- `newRandomToken` (`session_token.go`)

## Dependencies
- Uses: `auth/repository`, `auth/model`, `platform/audit`, `platform/config`, `platform/postgres` (`TransactionDB`)
- Used by: `auth/controller`, `auth/middleware`, `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/service -count=1
```

## Conventions
Google sign-in runs the user upsert or sub bind, the invite activation with its audit rows, and `issueSessionInTx` in one transaction, so a refusal rolls everything back; the state is consumed before the nonce check. Session creation and its audit row share one transaction; a failed rollback keeps both causes.

`EnsureOwner` counts platform admins, not users, and `createOwner` inserts a `platform_admin` explicitly. Password `Login` accepts only platform admins: a member (or any user without a hash) takes the decoy compare path, so the error is the same `AUTH_INVALID_CREDENTIALS` and the timing matches a wrong password. The hasher sits behind the small `passwordChecker` interface so tests can spy on the decoy.
