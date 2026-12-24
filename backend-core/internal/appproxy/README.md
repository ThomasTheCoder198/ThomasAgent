# App proxy

## Purpose

The generic data plane between the browser and an app (today only ragx): `/api/v1/orgs/{orgId}/apps/ragx/{path}` forwards to `{CORE_RAGX_URL}/v1/{path}` with a short-lived App token for that org. Core does not know the app's individual routes, only path prefixes and their permissions (see Conventions). M3a reuses this domain for Custom Apps. It does not own organizations (`RequireOrg` comes from `internal/organization`) or the ragx client (`internal/platform/ragx`).

## Entry points

| Folder | Holds | Example |
|---|---|---|
| `controller/` | Reads the request (body capped by `CORE_HTTP_MAX_BODY_BYTES`), writes the app's answer back | `AppProxyController.HandleForward` |
| `service/` | Path, method and `Idempotency-Key` checks; picks the scope | `AppProxyService`, `Forwarder` |
| `model/` | `AppCall`, `AppResponse`, the method-to-scope table, the path-to-permission rules | `ForwardedMethods`, `ScopeFor`, `RequiredFor`, `AppProxyLabel` |

Middleware order on the route: `LimitRequestDuration` → `RequireSession` (CSRF on unsafe methods) → `RequireOrg` → the proxy.

## Dependencies

- Uses: `platform/ragx` (`Caller.Forward`), `platform/httpx` (header names, `ValidIdempotencyKey`), `platform/apptoken` (scopes), named catalog errors.
- Used by: `cmd/core` (routes and composition root).

## Run & test

```bash
cd backend-core
go test ./internal/appproxy/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run AppProxy -count=1 -p 1
```

## Conventions

- **Deliberate change (RBAC B4, spec §6.3):** the old rule "core never learns app routes" no longer holds. Core still does not know individual app routes, but it knows path **prefixes and their permissions** from `contracts/permissions.json` (`appProxy`, generated as `permission.AppProxyGroups`). A new ragx route under a known prefix is judged by method and shape; one under an unknown prefix is admin-only until the contract lists it.
- The route carries the label `AppProxy`; the label check resolves it at request time with `model.RequiredFor(method, path)` and applies the same principal check as any label. A non-member never gets here (`RequireMember` answers `NOT_FOUND` first); a member without the permission gets `FORBIDDEN`; the platform admin passes every label.

| Method and path (after the org prefix) | Needs |
|---|---|
| `GET`/`HEAD` under a known prefix | `<group>.read` |
| `GET knowledge-bases/{kb}/files/{file}/preview` and `.../download-url` (citation) | any of `chat.use`, `conversations.read`, `knowledge_bases.read` |
| `POST knowledge-bases` | `knowledge_bases.create` |
| `DELETE knowledge-bases/{kb}` | `knowledge_bases.delete` |
| any other `POST`/`PUT`/`PATCH`/`DELETE` under `knowledge-bases` (uploads, confirm, retry, file or source delete, rename) | `knowledge_bases.update` |
| `POST jobs/.../replay` | `debug.update` |
| `DELETE jobs/...` | `debug.delete` |
| unknown prefix (`orgs/...`), any other method or shape | platform admin only |

- The decision is made on the **normalized** path (`NormalizeAppPath`): URL-decoded once by gin, duplicate slashes collapsed, `.` dropped, `..` resolved and never above the root. `knowledge-bases/x/../../orgs` is judged as `orgs`, so a crafted path cannot match a weaker rule. The service still refuses a non-canonical path with `NOT_FOUND` before anything is forwarded.
- A refusal is logged once, at WARN (`permission denied`), with the path **prefix** (`path_prefix`), the missing permission and the user id; the full path and its ids are never logged.
- Scope by method (one table, `model.methodScopes`, drives both the registered methods and the scope):

| Method | Scope |
|---|---|
| `GET`, `HEAD` | `kb:read` |
| `POST`, `PUT`, `PATCH`, `DELETE` | `kb:write` |

  Other methods are not registered (`OPTIONS` would skip CSRF), so gin answers 405. The proxy token never carries `kb`; `oid` is the org `RequireOrg` loaded.
- `{path}` (gin's leading `/` removed) must match `^[A-Za-z0-9._~/-]+$`, contain no `..`, no `.` segment and no `//`, be non-empty and not end with `/`; otherwise `NOT_FOUND` with no ragx call.
- Only `Content-Type`, `Idempotency-Key` (`^[A-Za-z0-9_-]{8,128}$`, else `VALIDATION_FAILED` on field `Idempotency-Key`), `Accept-Language` and core's `X-Request-Id` are forwarded; never cookies or the browser's `Authorization`.
- Error table (ragx answer → core answer). The path, scope and key checks live in `service/`; the table and the response cap (`CORE_RAGX_MAX_RESPONSE_BYTES`) live in `ragx.Caller.Forward`.

| Ragx answers | Core answers |
|---|---|
| 2xx, or 4xx whose catalog code has exactly that status | verbatim status, `Content-Type` and body |
| `401` | `RAGX_UNAVAILABLE` 503 (key misconfiguration) |
| `403` | `NOT_FOUND` 404 (the route needs a scope the UI never gets) |
| 1xx/3xx/5xx, unknown code, code/status drift, timeout, unreachable, body over the cap | `RAGX_UNAVAILABLE` 503 |

  5xx bodies read `INTERNAL_ERROR` + `requestId`; `RAGX_UNAVAILABLE` shows only in the status and the boundary log.
- Responses carry `Cache-Control: no-store` and `X-Content-Type-Options: nosniff` (the app's Content-Type is served from core's origin); a 204 or a HEAD answer writes no body.
- One `ragx call` log line per request (method, route, status, `duration_ms`, `request_id`, `jti`), never the token or a body.

## Common failures

- 503 on every call with a `401` cause in the log → `CORE_APP_SIGNING_KEY_ID` or the key does not match ragx's `RAG_CORE_PUBLIC_KEYS` → fix the key pair.
- 409 `ORG_NOT_PROVISIONED` → the org is not `ready` → Retry the provision.
- 404 on a ragx route that exists → it needs `org:provision` or `tool:*`, which the UI never gets.
