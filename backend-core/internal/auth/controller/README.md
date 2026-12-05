# Auth controller

## Purpose
HTTP handlers for login, logout, the current user, the public provider list and the Google sign-in redirects. Reads the request, calls `AuthService` and the limiter, writes DTOs and cookies; no business rules.

## Entry points
- `AuthController`, `NewAuthController` (`auth_controller.go`)
- `HandleProviders`, `HandleGoogleStart`, `HandleGoogleCallback` and the `ProvidersPath`/`GoogleStartPath`/`GoogleCallbackPath` constants (`google_login_controller.go`): browser navigations that always answer with a redirect, `/login?error=<CODE>` on refusal; the callback runs `LoginLimiter.CheckIP` and clears `thomas_login_nonce` on every outcome
- `clientIP`: thin call to `httpx.ClientIPResolver` for the address the limiter counts (`client_ip.go`)

## Dependencies
- Uses: `auth/service`, `auth/limiter`, `auth/dto`, `auth/util`, `auth/middleware`, `platform/httpx`
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/controller -count=1
```

## Conventions
A forwarding header is honored only when the direct peer is a trusted proxy; the rightmost untrusted hop is the client.
