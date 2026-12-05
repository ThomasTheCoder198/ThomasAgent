# Auth clients

## Purpose
Adapts outside APIs for auth. Today: Google sign-in, which turns an authorization code (with its PKCE verifier) into the verified `GoogleIdentity`. It keeps no Google token.

## Entry points
- `GoogleSignInClient` (`NewGoogleSignInClient`, `AuthorizationURL`, `Identity`, `NewVerifier`) in `google_signin_client.go`, built by `cmd/core/google_login.go`.

## Dependencies
- Uses: `internal/google/client.OAuthClient` (shared OAuth client, never the google domain service) through a consumer-declared interface. Used by: `auth/service` (declares `GoogleSignIn`).

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/client -count=1
```

## Conventions
Nothing here logs or returns a code, token or email: failures are catalog errors without the remote body.
