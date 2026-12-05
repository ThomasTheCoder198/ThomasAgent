# Widget

## Operator visitors (M7 7.2-2)
`VisitorService` and `VisitorController` add visitor listing, conversation listing, full stored transcripts and erase under the Agent widget route. Lists use `(last_seen_at DESC, id DESC)` keyset cursors and `CORE_CONVERSATION_PAGE_DEFAULT_LIMIT`; spend is the visitor's lifetime ledger sum. Every read pins tenant, widget and visitor. Erase locks the visitor, signals running runs through the same Redis control bus as chat Stop, nulls ledger visitor ids, cascades the visitor, and writes `widget.visitor.erased` in one transaction. Audit contains actor `operator` and a 16-character SHA-256 prefix `vidHash`, never visitor ids or identity fields. No UI surface is changed by this backend task.

## Purpose
The public chat widget of an Agent (M7). The operator registry creates or updates the Agent's widget, reads its embed snippet and today's spend, rotates its public key, and deletes it. Operator visitor listing, transcripts and erase are implemented; public sessions, the frame and the run channel arrive in later M7 tasks. An Agent has at most one widget (`widgets.agent_id` is unique). Every operation takes the org from trusted context (`RequireOrg`); the platform tenant `default` never owns a widget.

## Entry points
| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only | `WidgetController.HandlePutWidget` |
| `dto/` | JSON request and response types | `WidgetRequest`, `WidgetResponse`, `DeleteWidgetResponse` |
| `service/` | Rules, transactions, audit | `WidgetService` / `NewWidgetService` |
| `repository/` | SQL only | `WidgetRepo` / `NewWidgetRepo` |
| `model/` | Domain types and rules | `Widget`, `NormalizeOrigin`, `NormalizeInput`, `NewPublicKey`, `EmbedSnippet` |

Routes (inside `RequireOrg`, registered in `cmd/core/routes.go`): `GET|PUT|DELETE /api/v1/orgs/{orgId}/agents/{agentId}/widget`, `POST …/widget/rotate-key`.

## Dependencies
- Uses: `agent` (existence check through the consumer-declared `AgentReader`), `platform/audit`, `platform/config` (`WidgetConfig`), `platform/postgres`, `platform/tenant`, `platform/httpx`, named catalog errors.
- Used by: `cmd/core`.

## Run & test
```bash
cd backend-core
go test ./internal/widget/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
- Origins are stored normalised (`scheme://host[:port]`, https, http only for `CORE_WIDGET_DEV_HTTP_HOSTS`, no path, query or wildcard) and de-duplicated. A bad one answers `400 WIDGET_ORIGIN_INVALID` with `details.origin` = its index; the entry itself is never echoed. IDN hosts are lower-cased and converted to ASCII punycode for exact browser-origin matching.
- The public key is `wk_` + 24 base62 characters from `crypto/rand`, public, and identifies only. Rotating it kills the old key at once.
- A PUT replaces the settings (an omitted cap means no cap); `retentionDays` omitted means the configured default on create and the stored value on update.
- "Today" is the UTC day, like every other budget in core.
- Audit (`widget.created|updated|key_rotated|deleted`, actor `owner`) is written in the same transaction; it names changed fields, never the greeting, origins or keys.
- Deleting the widget cascades to its visitors and conversations; `llm_usage` rows stay (no foreign key by design).

## Visitor sessions (M7 7.3-1)
The public surface starts here: `GET /public/v1/widgets/{key}/config`, `POST …/sessions`, `PATCH …/visitor` (name + email) and `DELETE …/visitor` (self-erase), served only by the widget listener (`CORE_WIDGET_ENABLED`, `CORE_WIDGET_LISTEN_ADDR`, dev `:8085`), which mounts no session, CSRF or `/api/v1` route. A session request spends the per-IP budget first (`CORE_WIDGET_SESSION_PER_IP_PER_MINUTE`, keyed HMAC in Redis, 429 with `retryAfterSeconds` and `Retry-After`), then resolves the key (unknown, disabled or Agent-less all `404 WIDGET_NOT_FOUND`), checks `parentOrigin` against the allowlist (`403 WIDGET_ORIGIN_NOT_ALLOWED`), creates or resumes the visitor (credential kept only as SHA-256; a wrong pair, an id without a credential or the reverse is `401 VISITOR_TOKEN_INVALID`) and issues the HS256 token (`typ thomas-visitor+jwt`, claims `iss oid wid aid vid po sid iat exp jti`, TTL `CORE_WIDGET_TOKEN_TTL`, zero leeway). `VisitorAuth` verifies the token on `PATCH|DELETE …/visitor`, that its widget still owns the route key and is enabled, and puts the tenant (`oid`) and `VisitorClaims` in the context; every failure is the same 401. `SameOrigin` refuses a browser call whose `Sec-Fetch-Site` is not `same-origin` (or whose `Origin` is not `CORE_WIDGET_PUBLIC_ORIGIN`) and no `Access-Control-*` header is ever sent. Metrics: `core_widget_sessions_total{outcome}`, `core_widget_rate_limited_total{limit}`. The session log line carries `widget_id` and the outcome, never the token, credential, name, email or IP.


## FB-1b collections
Operator and public conversation previews contain only the newest configured default message page. Dedicated `/messages` reads page backwards by sequence/id. Public conversation routes are visitor-token authenticated and use the signed widget/visitor/org; public history exposes text parts and empty metadata, while operator history keeps stored parts. The widget client loads one newest page.

Spend caps (7.4-3): the public chat refuses a message with `402 WIDGET_BUDGET_EXCEEDED` (`details.scope` `platform|org|widget|visitor`) once a daily cap is reached, before any run exists; the first platform, org or widget block of a UTC day also writes audit `widget.budget_exceeded` and increments `core_widget_budget_blocked_total` once, which the Grafana rule `core-widget-budget-blocked` alerts on. See `service/README.md`.

- `todaySpendUsd` (widget) and `spendUsd` (visitors) are omitted for a member without `usage.read` (RBAC D12, `costmask`); `dailyUsd` and `visitorDailyUsd` are settings and stay.

## Page sessions (RBAC D10)
A visitor keeps its identity in the browser, but a chat belongs to one page load. `POST …/sessions` takes an optional `pageSessionId` (UUID, else `VALIDATION_FAILED` on that field); core signs it into the token as `sid` and, when it is absent (a frame cached from before this change), mints a fresh one, so that frame works and starts blank. A token refresh in the same page sends the same id and keeps its conversation. New widget conversations store `conversations.widget_session_id`. Every public conversation read and write (list, transcript, messages, source preview, chat, stop) matches the token's `sid`; the operator routes ignore it and still see every session. Rows from before the column was added are NULL and are never publicly readable again. Visitor identity, spend caps and self-erase are per visitor and unchanged: erase removes the visitor's conversations of every session.
