# Widget middleware

## Purpose
Guards of the public widget routes on the widget listener: they decide whether a call may reach a handler and put the verified visitor in the request context.

## Entry points
- `LogAccess(logger)` enriches the shared HTTP access log with the server-resolved `widget_id` on config, session and visitor routes, including failures after lookup. Before lookup it is empty; no additional DB lookup is made for logging. Metadata is request-local and safe when the request timeout races the handler.
- `VisitorAuth(authenticator)` (`visitor_auth.go`): bearer token -> `PublicWidgetService.Authenticate` -> context gets `tenant.WithID(oid)` and `VisitorClaims` (read with `ClaimsFromContext`). A missing or malformed header and every verification failure are `401 VISITOR_TOKEN_INVALID`; an infrastructure error keeps its own status.
- `SameOrigin(publicOrigin)` (`same_origin.go`): refuses with `403 WIDGET_ORIGIN_NOT_ALLOWED` a call whose `Sec-Fetch-Site` is present and not `same-origin`, or, without that header, whose `Origin` is present and not `CORE_WIDGET_PUBLIC_ORIGIN`. It never writes a CORS header.

## Dependencies
- Uses: `widget/model`, `platform/httpx`, `platform/tenant`, named catalog errors
- Used by: `cmd/core` (`widget_server.go`)

## Run & test
```bash
cd backend-core
go test ./internal/widget/middleware -count=1
```

## Conventions
`SameOrigin` is first on the group, so a cross-site call is refused before the token or the rate limit is touched. A non-browser client sends neither header and passes: it can lie about anything, which is what the rate limits and spend caps bound.

`VisitorAuth` also puts the verified visitor in the context (`platform/visitorctx`), so every conversation and run query behind a public route is scoped to that visitor.
