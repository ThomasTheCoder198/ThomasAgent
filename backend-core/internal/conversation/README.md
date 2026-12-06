# Conversation

## Purpose

Owns conversations, their messages (AI SDK `UIMessage` parts), runs and run steps, and the org-scoped Conversations API (`/api/v1/orgs/{orgId}/conversations`). A conversation belongs to one authenticated end-user and is bound to one Agent at creation. It does not run models; the M2 chat runtime drives it through the `ChatStore` persistence port. The API reads one ragx fact: the name of the Agent's KB.

## Entry points

The domain follows the layers of every core domain; a request flows `controller → service → repository`, and `model` and `dto` are plain types.

| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only: read the request, call one service, write a DTO | `ConversationController.HandleListConversations` |
| `dto/` | JSON request and response types and their conversions from `model` types | `ConversationSummaryResponse`, `ConversationDetailResponse`, `ChatScopeResponse` |
| `service/` | Business rules and transactions: paging, scope, the chat store | `ConversationService`, `ChatStore` / `ChatStoreImpl` |
| `model/` | Domain types and their rules; `RunStep.Detail` stores metadata-only diagnostics (legacy rows default to `{}`) and never user or document text | `Conversation`, `Message`, `History`, `Run`, `RunStep`, `Page`, `PageMeta` |
| `repository/` | SQL only, one table per file (`XRepo` interface + implementation) | `ConversationRepo`, `MessageRepo`, `RunRepo` |

- Routes (registered in `cmd/core/routes.go` inside `RequireOrg`): `GET /api/v1/orgs/{orgId}/conversations`, and `GET`, `PATCH` and `DELETE /api/v1/orgs/{orgId}/conversations/{conversationId}`. UI wired in 2c-x.
- `ChatStore` is the port M2b's run loop uses; `cmd/core/container.go` exposes it as `ServiceContainer.ChatStore`.

## Dependencies

- Uses: `agent/repository` (agent lookups), `agent/service` (`KnowledgeBaseLookup`, implemented by `platform/ragx`), `platform/postgres` (DBTX, `WithTransaction`), `platform/tenant`, `platform/httpx`, named catalog errors.
- Used by: `cmd/core`, the M2 chat runtime, and `internal/inspector` (reads a run, its steps and its conversation owner).

## Run & test

```bash
cd backend-core
go test ./internal/conversation/... -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run "TestChatRepositories|TestChatMigration|TestChatStore_|TestConversationHTTP_|TestTenantIsolation_" -p 1 -count=1
```

## Conventions

- Every row carries `tenant_id` and is read under the tenant in ctx, never under a client parameter. Conversation writes and the own-only list also checks `user_id` from the authenticated context; another user sees the same not-found result as another org. The wider read for a holder of `conversations.read` is the one exception (see "Members read all, write only their own (RBAC B5)" below).
- `conversations.channel` is `app` or `widget` (M7). Widget conversations have no `user_id` (they name a visitor), so every write, and the own-only list, keep filtering by the authenticated `user_id`, and that list also filters `channel = 'app'`: a widget conversation never shows in the own-only list. The readable scope (RBAC B5, the admin and `conversations.read`) lists every channel.
- `conversations.channel` also takes `mcp` (agent MCP server): the owner is an MCP key (`mcp_key_id`, `platform/mcpcaller`), the row has no user, visitor or widget, and the own-only list stays app-only. Channel `mcp` conversations are not touched by the app retention purge: `MCPRetentionService.PurgeInactiveMCPConversations` (job `mcp-conversations.purge`, `CORE_MCP_SERVER_RETENTION`) deletes the idle ones in batches (`CORE_MCP_SERVER_PURGE_BATCH`), skipping any with a running run; `llm_usage` rows stay.
- Messages are keyed `(conversation_id, id)`, so a client-chosen id is scoped to its conversation.
- `seq` is assigned by `InsertMessage` while the caller holds the conversation row lock (`GetConversationForUpdate`).
- One `running` run per conversation, enforced by the partial unique index `uq_runs_one_active`; a violation is `RUN_ALREADY_ACTIVE`.
- A child insert proves its parent is in the tenant (`INSERT ... SELECT ... FROM <parent> WHERE tenant_id = ...`), and composite foreign keys `(parent_id, tenant_id)` back it in the database, so no row can name another org's parent.
- `GetRun` answers `RUN_NOT_ACTIVE` for another org's run, so a run id never leaks.
- Paging (A2-11), the chat store rules (A2-14, A2-15, `History.PeakInputTokens`) and the scope rules are in `service/README.md`.

## Attachments of a deleted conversation (M5 5.2-6)

Every way a conversation row goes away (the user's delete, `PurgeInactiveConversations`, an Agent or org cascade) fires the database trigger `mark_conversation_attachments_deleted`, which sets `delete_requested_at` on that conversation's `chat_attachments` in the same statement; the `attachments.purge` job then removes them from ragx and drops the rows. No Go code of this module touches attachments.

## Members read all, write only their own (RBAC B5, spec §6.2)

- **Writes are owner-only, the admin included.** Chat, stop, steer, approve, rename and the attachment writes keep using `GetConversation` / `GetConversationForUpdate` / `execOne`, which only match the creator. A foreign conversation id answers `CONVERSATION_NOT_FOUND` (a chat send reaches the id conflict and says the same; stop and steer answer as for an unknown run). Do not route a write through `GetReadable`.
- **Reads widen with `conversations.read`.** `ConversationService.Get`/`Messages`, the inspector and the attachment reads call `GetReadable(includeOthers)`, where `includeOthers` comes from `platform/convaccess.Holds(ctx, principals, permission.ConversationsRead)` (the admin holds every code). With it, the repository reads by tenant, but leaves out conversations whose `user_id` is a `platform_admin` (`NOT EXISTS` on `users`, so widget and MCP rows, whose `user_id` is NULL, stay visible). The caller's own rows always match, so the admin reads their own. Without a principal (a worker, a widget visitor, an MCP key, a test) nothing widens.
- **The admin's conversations are hidden from members**, for the list and for every direct-id read: the answer is `CONVERSATION_NOT_FOUND` (inspector: `NOT_FOUND`), as for an unknown id. This covers old rows too, so no data migration. The attachment list is the one exception that cannot copy an unknown id: an unknown conversation has no files, so its list is an empty 200 where a hidden or foreign one is 404 (as it already was for a foreign conversation).
- **List**: `GET /conversations` is one list, scoped by the caller's permissions alone (owner decision 2026-12-06; there is no `owner` parameter and a stale one is ignored, never an error). The platform admin sees every conversation of the org (platform chats of all users, widget, MCP). A member with `conversations.read` sees every conversation except those created by the admin, their own included. Any other member, and a caller with no principal, sees only their own platform conversations. The list never answers `FORBIDDEN`; the route label `OwnerOr(conversations.read)` only turns away a member with neither `chat.use` nor `conversations.read`. Rows and the detail carry `source` (`platform|widget|mcp`) and `createdBy {userId, displayName} | null` (null for widget and MCP), so the UI can label read-only conversations.
- **Delete**: the creator always; another user's (or a widget or MCP conversation) needs `conversations.delete` (`DeleteConversation(..., includeOthers)`); without it `CONVERSATION_NOT_FOUND`. A member never deletes the admin's.
- The route labels (`OwnerOr(conversations.read|delete)`) only let a request in; these services decide ownership.
- Run `TestConversations_*` for the whole rule set.

- **Money is hidden without `usage.read` (RBAC B6, D12).** For a principal that lacks it, `Get` and `Messages` strip `costUsd` from the stored `data-usage` parts (`costmask.StripParts`) and `lastRun` carries no `costUsd` key (`RunSummary.CostHidden`, omitted by `costmask.Cost`). The admin and a holder of `usage.read` keep the amounts.
