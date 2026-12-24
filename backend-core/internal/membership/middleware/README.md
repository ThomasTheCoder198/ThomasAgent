# Membership middleware

## Purpose
Request-time authorization for RBAC (spec `docs/superpowers/specs/2026-12-05-rbac-members-design.md` §5, §6.1). Every route behind `RequireSession` carries exactly one **label**; a route without one is refused. The principal (who, what kind, which org, which permissions) is loaded on every request and never cached across requests, so a permission change applies on the next request.

## Entry points
- `RequireMember(MembershipLookup)`: after `RequireSession`, **before** `RequireOrg`, on every route with `:orgId`. The platform admin passes without a lookup. A member needs an active membership of the path org. A non-member, a pending invitee, an unknown or soft-deleted org: `NOT_FOUND`, so nothing about another org's state (`ORG_DELETING`, `ORG_NOT_PROVISIONED`) leaks. A user of unknown kind: `FORBIDDEN`.
- `PrincipalFromContext(ctx)`, `WithPrincipal`; `model.Principal{UserID, Kind, OrgID, Permissions}` lives in `internal/membership/model` (plan D5), `Can(code)` is true for every code for the admin.
- Labels: `Perm(code)`, `AnyOf(codes…)`, `OwnerOr(code)` (passes `chat.use` or the code; the service decides "own"), `PlatformAdmin()`, `Authenticated()`, `AppProxy(pathParam, resolver)` (the label check asks the resolver for the label of the proxied path at request time; the proxy's resolver is `appproxy/model.AppProxyLabel`, rules in the app proxy README), `OrgQuery(queryParam, code, lookup)` (B6, the `/usage*` routes: the admin passes; a member must name an org in `?orgId=`: none → `FORBIDDEN`, an org they are not an active member of → `NOT_FOUND` as `RequireMember` answers, a member without `code` there → `FORBIDDEN`. The label check loads the membership with the same lookup and puts that org's principal in ctx before the handler runs; no lookup wired fails closed).
- `(*LabelRegistry).Register(group, method, path, label, handlers…)` records the label and mounts the label check before the handler. It panics on an unknown permission code, an empty or zero label and a duplicate route. (The plan wrote `Register` as a package function; it is a method because the registry is injected, not global.)
- `DenyUnlabeled(registry)`: group-level middleware right after `RequireSession` on the `session` and `stream` groups. A matched route the registry does not know answers `FORBIDDEN`, so runtime deny-by-default does not depend on the route test.
- The label check that `Register` mounts runs after `RequireOrg`: `FORBIDDEN` when the label does not allow the principal. On a route with no org the principal is built from the session user only, so a member passes only `Authenticated`.
- `ContextPrincipalReader`: gives `service.MemberService` the loaded principal (`UNAUTHENTICATED` when none).

## Order of middleware
`RequireSession` (sets user, tenant, audit actor) → `DenyUnlabeled` → `RequireMember` (routes with an org) → `RequireOrg` → label check → handler. The chat stream group has the same chain.

## Logging
A refusal for a missing permission is logged once, at WARN, `permission denied`, with method, route pattern, the label (it names the missing permission; for the app proxy the resolved one, plus `path_prefix`, never the full path) and the user id. No email address. An unlabeled route logs `route has no permission label`.

## Dependencies
- Uses: `internal/auth/middleware` (session user), `internal/platform/{permission,httpx}`, `internal/errors`.
- Used by: `cmd/core` (routes, container), `widget/controller` (`PrincipalFromContext` for widget create).

## Run & test
```bash
cd backend-core
go test ./internal/membership/... ./cmd/core -run "Routes|Middleware|Enforce|Principal|Register|DenyUnlabeled" -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run "TestAuthz|TestOrgs_|TestMe_|TestAudit_ActorFromSession" -p 1 -count=1
```
`cmd/core/routes_authz_test.go` walks the real route table: every non-public route must have a label with known codes, and a member of org A holding every permission must get `NOT_FOUND` on every route of org B.

## Conventions
- Routes are registered only through `labeledRoutes` in `cmd/core` (it calls `Register`); the public routes (health, JWKS, login, the Google sign-in routes of B7, the widget's `/public/` API) are an explicit allowlist in `routes_authz_test.go`.
- `Authenticated()` is a fixed list: `/auth/me`, `/auth/logout`, `GET /orgs`, the MCP and Drive OAuth callbacks, `GET /orgs/:orgId` and `GET /orgs/:orgId/conversations` (both also need membership; the conversation list is scoped by permission in its service and never refused, owner decision 2026-12-06).
- `PUT …/widget` is labeled `widget.update`; the widget controller requires `widget.create` when the agent has no widget yet.
- `/usage*` is `OrgQuery(usage.read)` (B6, spec §6.4): with no `orgId` it stays admin-only. The org budget routes (`/orgs/:orgId/budget*`) and `/budget*` stay `PlatformAdmin`: `usage.read` opens usage, never the caps. The app proxy is `AppProxy`; its per-path permission is resolved by `appproxy/model.RequiredFor` (B4).
- Mapping notes: resend is `members.update`; disconnecting a Composio account is `tools.delete` (by method); attachment presign, confirm and delete, rename and stop/steer are `chat.use` (the service checks ownership); save-to-KB is `knowledge_bases.update` (the service also needs `chat.use` and ownership); the visitors routes use `conversations.read` and `conversations.delete`.

## Route labels
Generated from the registry by the route test; `:orgId` routes run behind `RequireMember`. Keep this table in sync when a route is added.

| Method | Path (under `/api/v1`) | Label |
|---|---|---|
| `DELETE` | `/model-roles/:role` | `platformAdmin` |
| `DELETE` | `/models/:modelId` | `platformAdmin` |
| `DELETE` | `/orgs/:orgId` | `platformAdmin` |
| `DELETE` | `/orgs/:orgId/agents/:agentId` | `perm(agents.delete)` |
| `DELETE` | `/orgs/:orgId/agents/:agentId/widget` | `perm(widget.delete)` |
| `DELETE` | `/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId` | `perm(conversations.delete)` |
| `DELETE` | `/orgs/:orgId/apps/:appId` | `perm(tools.delete)` |
| `DELETE` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `DELETE` | `/orgs/:orgId/composio` | `perm(tools.delete)` |
| `DELETE` | `/orgs/:orgId/composio/toolkits/:slug/account` | `perm(tools.delete)` |
| `DELETE` | `/orgs/:orgId/conversations/:conversationId` | `ownerOr(conversations.delete)` |
| `DELETE` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId` | `perm(chat.use)` |
| `DELETE` | `/orgs/:orgId/eval-candidates/:candidateId` | `perm(debug.delete)` |
| `DELETE` | `/orgs/:orgId/google/connection` | `perm(knowledge_bases.update)` |
| `DELETE` | `/orgs/:orgId/jobs/dead-letters/:source/:entryId` | `perm(debug.delete)` |
| `DELETE` | `/orgs/:orgId/knowledge-bases/:kbId/sources/:sourceId` | `perm(knowledge_bases.update)` |
| `DELETE` | `/orgs/:orgId/mcp-servers/:serverId` | `perm(tools.delete)` |
| `DELETE` | `/orgs/:orgId/members/:memberId` | `perm(members.delete)` |
| `DELETE` | `/orgs/:orgId/model-roles/:role` | `platformAdmin` |
| `DELETE` | `/providers/:providerId` | `platformAdmin` |
| `GET` | `/apps/signing-keys` | `platformAdmin` |
| `GET` | `/auth/me` | `authenticated` |
| `GET` | `/budget` | `platformAdmin` |
| `GET` | `/google/oauth/callback` | `authenticated` |
| `GET` | `/mcp/oauth/callback` | `authenticated` |
| `GET` | `/model-roles` | `platformAdmin` |
| `GET` | `/models` | `platformAdmin` |
| `GET` | `/orgs` | `authenticated` |
| `GET` | `/orgs/:orgId` | `authenticated` |
| `GET` | `/orgs/:orgId/agents` | `perm(agents.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId` | `perm(agents.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/mcp-keys` | `perm(mcp_keys.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/source-options` | `perm(agents.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/tool-sources` | `perm(agents.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/widget` | `perm(widget.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/widget/visitors` | `perm(conversations.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations` | `perm(conversations.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations/:conversationId` | `perm(conversations.read)` |
| `GET` | `/orgs/:orgId/agents/:agentId/widget/visitors/:visitorId/conversations/:conversationId/messages` | `perm(conversations.read)` |
| `GET` | `/orgs/:orgId/apps` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/apps/:appId` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/apps/:appId/tools` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/apps/:appId/versions` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `GET` | `/orgs/:orgId/budget` | `platformAdmin` |
| `GET` | `/orgs/:orgId/composio` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/composio/accounts` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/composio/toolkits` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/composio/toolkits/:slug` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/composio/tools` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/conversations` | `authenticated` |
| `GET` | `/orgs/:orgId/conversations/:conversationId` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/conversations/:conversationId/attachments` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId/content` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId/image` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/conversations/:conversationId/messages` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/eval-candidates` | `perm(debug.read)` |
| `GET` | `/orgs/:orgId/google/connection` | `perm(knowledge_bases.read)` |
| `GET` | `/orgs/:orgId/google/picker-config` | `perm(knowledge_bases.update)` |
| `GET` | `/orgs/:orgId/jobs/dead-letters` | `perm(debug.read)` |
| `GET` | `/orgs/:orgId/jobs/ingest-summary` | `perm(debug.read)` |
| `GET` | `/orgs/:orgId/knowledge-bases/:kbId/sources` | `perm(knowledge_bases.read)` |
| `GET` | `/orgs/:orgId/mcp-servers` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/mcp-servers/:serverId` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/mcp-servers/:serverId/tools` | `perm(tools.read)` |
| `GET` | `/orgs/:orgId/members` | `perm(members.read)` |
| `GET` | `/orgs/:orgId/model-roles` | `platformAdmin` |
| `GET` | `/orgs/:orgId/runs/:runId/inspector` | `ownerOr(conversations.read)` |
| `GET` | `/orgs/:orgId/tool-calls` | `perm(tools.read)` |
| `GET` | `/providers` | `platformAdmin` |
| `GET` | `/usage` | `orgQuery(usage.read)` |
| `GET` | `/usage/days` | `orgQuery(usage.read)` |
| `GET` | `/usage/models` | `orgQuery(usage.read)` |
| `GET` | `/usage/roles` | `orgQuery(usage.read)` |
| `GET` | `/usage/tools` | `orgQuery(usage.read)` |
| `HEAD` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `PATCH` | `/models/:modelId` | `platformAdmin` |
| `PATCH` | `/orgs/:orgId` | `platformAdmin` |
| `PATCH` | `/orgs/:orgId/agents/:agentId` | `perm(agents.update)` |
| `PATCH` | `/orgs/:orgId/agents/:agentId/mcp-keys/:keyId` | `perm(mcp_keys.update)` |
| `PATCH` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `PATCH` | `/orgs/:orgId/conversations/:conversationId` | `perm(chat.use)` |
| `PATCH` | `/orgs/:orgId/mcp-servers/:serverId` | `perm(tools.update)` |
| `PATCH` | `/orgs/:orgId/members/:memberId` | `perm(members.update)` |
| `PATCH` | `/orgs/:orgId/tools/:toolId` | `perm(tools.update)` |
| `PATCH` | `/providers/:providerId` | `platformAdmin` |
| `POST` | `/auth/logout` | `authenticated` |
| `POST` | `/budget/raise-today` | `platformAdmin` |
| `POST` | `/models` | `platformAdmin` |
| `POST` | `/models/:modelId/reset` | `platformAdmin` |
| `POST` | `/models/:modelId/test` | `platformAdmin` |
| `POST` | `/orgs` | `platformAdmin` |
| `POST` | `/orgs/:orgId/agents` | `perm(agents.create)` |
| `POST` | `/orgs/:orgId/agents/:agentId/mcp-keys` | `perm(mcp_keys.create)` |
| `POST` | `/orgs/:orgId/agents/:agentId/mcp-keys/:keyId/revoke` | `perm(mcp_keys.delete)` |
| `POST` | `/orgs/:orgId/agents/:agentId/tool-sources/preview` | `perm(agents.update)` |
| `POST` | `/orgs/:orgId/agents/:agentId/widget/rotate-key` | `perm(widget.update)` |
| `POST` | `/orgs/:orgId/apps` | `perm(tools.create)` |
| `POST` | `/orgs/:orgId/apps/:appId/versions/:versionId/activate` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `POST` | `/orgs/:orgId/budget/raise-today` | `platformAdmin` |
| `POST` | `/orgs/:orgId/chat` | `perm(chat.use)` |
| `POST` | `/orgs/:orgId/composio/refresh` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/composio/toolkits/:slug/connect` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/conversations/:conversationId/attachments` | `perm(chat.use)` |
| `POST` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId/confirm` | `perm(chat.use)` |
| `POST` | `/orgs/:orgId/conversations/:conversationId/attachments/:attachmentId/save-to-kb` | `perm(knowledge_bases.update)` |
| `POST` | `/orgs/:orgId/google/oauth/start` | `perm(knowledge_bases.update)` |
| `POST` | `/orgs/:orgId/jobs/dead-letters/replay` | `perm(debug.update)` |
| `POST` | `/orgs/:orgId/knowledge-bases/:kbId/sources` | `perm(knowledge_bases.update)` |
| `POST` | `/orgs/:orgId/knowledge-bases/:kbId/sources/:sourceId/sync` | `perm(knowledge_bases.update)` |
| `POST` | `/orgs/:orgId/mcp-servers` | `perm(tools.create)` |
| `POST` | `/orgs/:orgId/mcp-servers/:serverId/oauth/start` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/mcp-servers/:serverId/refresh` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/mcp-servers/:serverId/test` | `perm(tools.update)` |
| `POST` | `/orgs/:orgId/members` | `perm(members.create)` |
| `POST` | `/orgs/:orgId/members/:memberId/resend` | `perm(members.update)` |
| `POST` | `/orgs/:orgId/provision` | `platformAdmin` |
| `POST` | `/orgs/:orgId/restore` | `platformAdmin` |
| `POST` | `/orgs/:orgId/runs/:runId/eval-candidate` | `perm(debug.create)` |
| `POST` | `/orgs/:orgId/runs/:runId/steer` | `perm(chat.use)` |
| `POST` | `/orgs/:orgId/runs/:runId/stop` | `perm(chat.use)` |
| `POST` | `/providers` | `platformAdmin` |
| `POST` | `/providers/:providerId/sync` | `platformAdmin` |
| `POST` | `/providers/:providerId/test` | `platformAdmin` |
| `PUT` | `/budget` | `platformAdmin` |
| `PUT` | `/model-roles/:role` | `platformAdmin` |
| `PUT` | `/orgs/:orgId/agents/:agentId/tool-sources` | `perm(agents.update)` |
| `PUT` | `/orgs/:orgId/agents/:agentId/widget` | `perm(widget.update)` |
| `PUT` | `/orgs/:orgId/apps/ragx/*path` | `appProxy` |
| `PUT` | `/orgs/:orgId/budget` | `platformAdmin` |
| `PUT` | `/orgs/:orgId/composio` | `perm(tools.update)` |
| `PUT` | `/orgs/:orgId/mcp-servers/:serverId/secret` | `perm(tools.update)` |
| `PUT` | `/orgs/:orgId/model-roles/:role` | `platformAdmin` |
