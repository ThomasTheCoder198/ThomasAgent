# Google sign-in state

## Purpose
Redis store of the single-use state of a started Google sign-in: the PKCE verifier and the nonce that also sits in the browser cookie.

## Entry points
- `Store.Put` (start), `Store.Take` (callback; GETDEL, so it works once), key prefix `core:login-oauth:` (plan D7).

## Dependencies
- Uses: Redis, `auth/model`. Used by: `auth/service` (declares `LoginStateStore`).

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/loginstate -count=1
```

## Conventions
Nothing here logs or returns a code, token or email: failures are catalog errors without the remote body.
