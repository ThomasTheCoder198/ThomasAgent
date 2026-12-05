# actor

Carries the audit actor of a request in `context.Context`.

- `RequireSession` (auth middleware) calls `WithActor(ctx, "user:<uuid>")` after it authenticates the cookie.
- `platform/audit.Record` reads it with `FromContext` and writes it as `audit_events.actor`. Without an actor
  (jobs, workers, login before a session exists) the caller's own constant (`owner`, `operator`, …) is kept, so
  system work is unchanged (plan RBAC D6).
- The value comes only from the authenticated session, never from a request parameter.
