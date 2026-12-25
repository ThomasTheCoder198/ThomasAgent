# features/auth

## Purpose

Owner sign-in and the server-side session check. Cookies (`thomas_session`, `thomas_csrf`) are set by core;
this module never stores credentials or tokens.

Sign-in follows the form rules of `frontend/AGENTS.md`: missing or malformed fields (`credentials.ts`) are explained in place, and a rejected sign-in is an error toast with the catalog message for the code in the current language (the request ID shows for 5xx only).

## Entry points

- `LoginForm.tsx` — validates, posts to `POST /api/v1/auth/login` and follows `next`; failures go through `useNotify().error`. `app/login/page.tsx` keeps the Newsreader hero and theme/language menu above a centred OS window sign-in form.
- `credentials.ts` — `validateCredentials` (email required and shaped like an address, password required).
- `session.ts` — `getMe(nextPath)` for server layouts; redirects to `/login?next=…` on `UNAUTHENTICATED` / `AUTH_SESSION_EXPIRED`.
- `paths.ts` — auth endpoints, routes, `safeNext` (same-origin path only, as the URL parser reads it), cookie name used by `proxy.ts`.

## Dependencies

- Uses: `lib/api/client`, `lib/api/server`, `lib/useNotify`, `features/preferences`, core auth endpoints (M0.2).
- Used by: `app/login`, `app/(workspace)/layout.tsx`, `proxy.ts`, `features/shell/UserMenu`.

## Run & test

```bash
npx vitest run features/auth
npm run e2e -- e2e/login.spec.ts
```

## Common failures

- Redirect loop to `/login` → core is unreachable or the cookie is not first-party → keep `/api/v1` on the same origin via the rewrite.

Secret forms use native POST as a fallback and keep submit disabled until hydration (`hooks/useHydrated`). Login posts only to `/login` natively; the proxy discards that body and redirects to a clean GET (server actions on the page, such as the language menu, pass). Credentials are never read from the URL.

## Session and kind

`getMe(nextPath)` (`session.ts`) reads `GET /auth/me`: `{ user, kind, memberships }` (`Me` in `types.ts`). A signed-out session redirects to login. The workspace layout builds the permissions context from `me` and the current org (`lib/permissions`).

## Public auth paths

`AUTH_PATHS.providers` and `/api/v1/auth/google/*` (`googleStart`, `googleCallback`) work without a session; `isPublicAuthPath` lists them with the login route. The web proxy never session-checks `/api/*` (the matcher excludes it and Next rewrites it to core), and `proxy.test.ts` pins that these paths stay unguarded.

## Google sign-in (members)

`app/login/page.tsx` reads `getAuthProviders()` (`providers.ts`, server only; a request that fails or gets no answer within 3 seconds means "no Google", so the admin form always works) and wraps the form in `LoginOptions`: an inline alert for `?error=<CODE>`, then, when `providers.google`, the `GoogleSignIn` link (outline Button on the `--field` surface so it matches the inputs in both themes, official 20px `GoogleMark` with a 12px gap, label "Tiếp tục với Google" / "Continue with Google") and an "hoặc / or" divider above the password form. The link is a plain navigation to `/api/v1/auth/google/start`; core redirects to Google and later back to `/` or `/login?error=<CODE>`. `loginError.ts` maps only catalog codes to the VI/EN message; any other value shows the generic `INTERNAL_ERROR` text, so query text is never rendered. The `next` target does not survive the Google round trip (core lands on `/`).

mock-core: `GET /api/v1/auth/providers` answers `{google:true}` (`MOCK_CORE_GOOGLE=off` hides the button); `/auth/google/start` redirects straight back with `AUTH_NOT_INVITED`.
