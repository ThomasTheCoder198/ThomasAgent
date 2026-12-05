# Auth

## Purpose

Bootstraps the operator (a `platform_admin`), verifies Argon2id passwords for admins only (members are password-less and sign in with Google, RBAC task B7), issues hashed sessions, and serves cookie-based login, logout and current-user endpoints.
M0.2 data belongs to the [Platform tenant](../../../docs/glossary.md) (`default`). Repository writes and reads require `tenant_id` from trusted server context through `tenant.ID`, which returns an error when scope is absent. Login and startup bootstrap explicitly establish platform scope; session middleware derives scope from the stored session row. Client and model parameters never select a tenant.

## Entry points

The domain follows the same layers as every core domain; a request flows `controller → middleware/service → repository`, and `model` and `dto` are plain types.

| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only, plus the trusted-proxy client IP they pass to the limiter | `AuthController.HandleLogin`, `HandleLogout`, `HandleMe` |
| `middleware/` | Gin middleware that guards other routes | `RequireSession`, `UserFromContext` |
| `dto/` | JSON request and response types | `LoginRequest`, `LoginResponse`, `MeResponse` |
| `service/` | Business rules and transactions (`AuthService` interface + `AuthServiceImpl`), Argon2id hashing, token generation | `EnsureOwner`, `Login`, `Authenticate`, `Logout` |
| `repository/` | SQL only (`UserRepo`, `SessionRepo`) | `FindSessionAcrossTenants`, `PurgeExpiredSessionsAcrossTenants` |
| `limiter/` | Redis login budgets per email+IP, email and IP | `LoginLimiter.Check`, `ResetLogin` |
| `model/` | Domain types and rules | `User`, `Session`, `IssuedSession`, `HashSessionToken` |
| `util/` | Cookie names and set/clear helpers shared by controller and middleware | `SessionCookie`, `CSRFHeader`, `ClearSessionCookies` |

`cmd/core/container.go` builds it; `cmd/core/routes.go` registers the paths. `PurgeExpiredSessionsAcrossTenants` is the explicit system-job entry point; `PurgeExpiredSessions` stays tenant-scoped for request use.

## Dependencies

- Uses: Postgres, Redis, typed `config.AuthConfig`, Argon2id, UUIDs, named catalog errors, `platform/audit`, Gin and shared httpx boundaries.
- Used by: core HTTP routing, the periodic expired-session purge job, and the provider HTTP integration test (real login).

## Run & test

```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./internal/auth/... ./tests/integration -count=1
```

Unit tests sit next to the code they cover and use `pgtest.Start` (migrated Docker Postgres) or a Redis container, with Ryuk disabled on this host. The HTTP flows (login, rate limiting through login, session and CSRF, event-stream gates, cookie clearing) live in `tests/integration/auth_*_test.go`.

## Conventions

Passwords, raw session tokens and secrets must never enter logs, errors or audit metadata. Errors propagate to the boundary for one log and shared HTTP formatting.

The browser never sends a user or tenant id. It sends the opaque `thomas_session` cookie (HttpOnly) and, on unsafe methods, `X-CSRF-Token` copied from the readable `thomas_csrf` cookie. Core stores only the SHA-256 of the session token; the session row decides user and tenant. Both cookies use Path `/`, SameSite Lax and the constructor's Secure flag. Their absolute expiry matches the session. Unsafe methods require `X-CSRF-Token` equal to the authenticated session's token with constant-time comparison; GET, HEAD and OPTIONS are safe. Logout requires CSRF, deletes the session and clears both cookies. When a session cookie no longer matches a live session (expired, purged by the job, or logged out elsewhere), `RequireSession` also clears both cookies in its 401 response, so the frontend proxy, which only checks that `thomas_session` exists, sends the user to login instead of looping on 401s.

Core has no service token: the `/internal` role was removed in M1.2 (ragx never calls core) and `CORE_SERVICE_TOKEN` was removed on 2026-10-14 (ruling R-ST). `INTERNAL_TOKEN_INVALID` stays in the catalog unused.

The Redis limiter atomically increments expiring email/IP, email-global and IP-only counters, repairs lost TTL, and returns the longest blocked bucket's remaining TTL in `Retry-After`. The typed limits are `CORE_AUTH_LOGIN_MAX_ATTEMPTS` (10), `CORE_AUTH_LOGIN_EMAIL_MAX_ATTEMPTS` (20), and `CORE_AUTH_LOGIN_IP_MAX_ATTEMPTS` (100), each at least one. The IP-only budget blocks one address spraying different emails. Identities use keyed HMAC-SHA256 of normalized email, keyed by `CORE_AUTH_LOGIN_LIMITER_KEY`. Successful login resets the email/IP and email-global counters; the aggregate IP budget remains until expiry. Redis/script failures reject the login with INTERNAL_ERROR before password validation. Rotation of the HMAC key resets email budgets.

The email-global bucket intentionally runs before password verification and still blocks a correct password once exhausted. Someone who knows the owner email can therefore lock that account out for the remaining window, including by rotating IPs. This retains brute-force protection across addresses; there is no successful-password exemption. The IP-only budget reduces spraying from a single address but cannot eliminate a distributed account lockout. Shared NAT addresses also share the IP budget; tune its higher default for trusted deployment traffic.

Forwarding headers default to disabled. With an explicitly configured header and trusted proxy CIDRs, only trusted RemoteAddr peers can forward an address; all header lines are joined in received order before traversal chooses the rightmost untrusted hop. Invalid forwarding chains fall back to RemoteAddr. The trusted edge proxy must append the actual connecting address.

Ordinary credential failures produce a warning with the request id and HMAC identity, without writing audit rows. The email counter's first blocked attempt records at most one credential-free audit event per window; audit failure cannot alter invalid-credential responses or the limiter response. Successful session creation and its audit row share one transaction; rollback failures preserve both causes.

Argon2 creation and comparison acquire a bounded semaphore using request cancellation. Cancelled waits return retryable DEPENDENCY_TIMEOUT errors. Iterations, memory, parallelism, salt length, key length and concurrency come from typed config; running hashes release their slot after completion.

Middleware preserves the response writer and request cancellation. Session reads compute `Expired` using database `now()` and use that same clock for last-seen refresh and purge. App-clock skew cannot override the database expiry decision. Session reads update last_seen_at only after CORE_AUTH_SESSION_TOUCH_INTERVAL and never for rows whose expiry has passed. `FindSessionAcrossTenants` establishes trusted scope from the token hash before the scoped `FindSession` query. The periodic system job deletes expired sessions across every tenant through `PurgeExpiredSessionsAcrossTenants`, preserving active sessions; request-path reads/deletes and `PurgeExpiredSessions` still require tenant context.

## Common failures

- An empty owner email or short bootstrap password requires CORE_AUTH_OWNER_EMAIL and CORE_AUTH_OWNER_PASSWORD. Expired or missing sessions return catalog auth errors.
- AUTH_CSRF_INVALID means the unsafe request omitted or mismatched X-CSRF-Token; RATE_LIMITED means an email/IP, email-global or IP-only attempt limit was exceeded. Login errors use the same response for unknown email and wrong password; `/me` exposes the user's ID, email and display name, their `kind` and, for a member, `memberships: [{orgId, permissions}]` (normalized codes, read from `MembershipDirectory` on each call; `[]` for the platform admin).

`users.kind` is `platform_admin` or `member`; `org_members` (migration `20261206000001`) holds a member's permissions per org and is read by the membership domain (B2). Password login refuses members through the decoy compare path, and `EnsureOwner` counts admins only. To test as a member without Google, follow `docs/runbooks/e2e-member-session.md`.

Emails are normalized before lookup. Only SHA-256 token hashes are stored; CSRF tokens accompany issued sessions. Session creation and successful-login audit recording share one transaction. Failed logins are logged without credentials; only the first account-limit transition is audited. Session lifetime, Argon2id parameters, hash concurrency, trusted-proxy header/CIDRs and bootstrap password length come from typed config. Bootstrap holds a transaction advisory lock before counting and creating users, so concurrent startups with different emails still create one owner. Session queries explicitly scope the trusted tenant, throttle `last_seen_at` refresh, and the service periodically purges expired rows. Login and `/me` responses use `Cache-Control: no-store`. `RequireSession` also puts the audit actor `user:<uuid>` in the context (`platform/actor`), so `platform/audit` names the signed-in user instead of a constant; the route labels and the membership check run after it (`internal/membership/middleware`).

## Google sign-in for invited members (RBAC B7)

Public routes (outside `RequireSession`, in the label allowlist): `GET /api/v1/auth/providers` (`{google: bool}`), `GET /api/v1/auth/google/start` and `GET /api/v1/auth/google/callback`. Every outcome of the two Google routes is a **redirect**, because the browser navigates to them: success goes to `CORE_PUBLIC_WEB_URL/` with `thomas_session` and `thomas_csrf` set (the callback URL `CORE_GOOGLE_LOGIN_REDIRECT_URL` is on the web origin, so the cookies belong to the web origin); a refusal goes to `/login?error=<CODE>` with `AUTH_NOT_INVITED`, `GOOGLE_OAUTH_FAILED`, `GOOGLE_NOT_CONNECTED`, `RATE_LIMITED` or `INTERNAL_ERROR` only.

- **State and login CSRF.** `StartGoogleLogin` stores `{verifier, nonce}` in Redis under `core:login-oauth:<state>` (TTL `CORE_AUTH_GOOGLE_STATE_TTL`, 10m; package `loginstate`) and the controller sets the nonce as the HttpOnly `thomas_login_nonce` cookie (Path `/api/v1/auth/google`, SameSite Lax, same Secure flag as the session cookies, max-age = state TTL). `CompleteGoogleLogin(ctx, state, code, nonce)` takes the state with GETDEL first, so any later refusal still spends it, then compares the cookie nonce in constant time. A callback without the cookie, or with another browser's, is refused with `GOOGLE_OAUTH_FAILED` and Google is never called. The cookie is cleared on every outcome. Deviation from the plan's signature: the nonce is an extra argument.
- **Identity checks.** `email_verified` must be true. The email is normalized with `NormalizeEmail`, like B2. The user is found by `google_sub`, then by email. The admin (found either way) is refused. A member with another `google_sub` is refused as `sub_mismatch` with one WARN that names no email; the admin removes and re-invites to bind a new account (spec 4.3). A member with `google_sub` NULL binds the incoming sub.
- **One transaction.** The user insert or bind, `ActivateInvitesAcrossTenants` (unexpired invites in live orgs, filtered with `EffectiveStatus` first), one `member.activate` audit row per activated membership (in that org's tenant, actor `user:<uuid>`), the live-membership check and the session with its `auth.login` row commit together. A user with no active membership in a live org is refused and everything rolls back, so a refusal leaves no user, no binding and no session. Every sign-in activates, not only the first, so an existing member invited to a new org gets it at the next sign-in.
- **Limiter and metrics.** The callback calls `LoginLimiter.CheckIP`, the IP budget shared with password logins. `core_auth_google_login_total{outcome}` counts `success`, `state_invalid`, `nonce_mismatch`, `exchange_failed`, `unverified_email`, `not_invited`, `sub_mismatch`, `admin_refused`, `no_live_org`, `error` (constants in `platform/metrics`). Logs never carry the code, token, state, nonce, sub or email.
- **Wiring.** `service.WithGoogleLogin(GoogleLoginDeps)` enables it (`cmd/core/google_login.go` builds the deps when `CORE_GOOGLE_CLIENT_ID`/`_SECRET` and `CORE_GOOGLE_LOGIN_REDIRECT_URL` are set); without it `GoogleLoginEnabled()` is false and `start` redirects with `GOOGLE_NOT_CONNECTED`. `client/` adapts the shared `google/client.OAuthClient` (scopes `openid email profile`, no Drive access, no refresh token kept).

Tests: `tests/integration/google_login_test.go` (fake Google token and userinfo server).
