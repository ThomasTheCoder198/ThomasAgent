# Widget

## Purpose
The public chat widget of an Agent (M7). This task (7.2-1) ships the operator registry: create or update the Agent's widget, read it with its embed snippet and today's spend, rotate its public key, delete it. Visitors, the public API, the frame and the run channel arrive in later M7 tasks. An Agent has at most one widget (`widgets.agent_id` is unique). Every operation takes the org from trusted context (`RequireOrg`); the platform tenant `default` never owns a widget.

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
