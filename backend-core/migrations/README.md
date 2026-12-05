# Core migrations

## Purpose
Owns the versioned Postgres schema embedded in the core executable.
The platform migration establishes the outbox and audit event tables.
The identity/registry migration establishes users, sessions, secrets, providers,
models, and tenant-specific model roles.
Sessions reference users with the composite `(tenant_id, user_id)` foreign key, and session/audit/LLM provider repository queries explicitly scope the Platform tenant.

`20261004000002_tenant_context_required.sql` removes all eight business-table
`tenant_id` defaults. Every INSERT supplies trusted context scope; Down restores
the old defaults without modifying row ownership.

## Entry points
- `20261006000001_request_id_columns.sql` adds `outbox.request_id` and `audit_events.request_id` (expand step).
- `20261007000001_drop_trace_columns.sql` drops `outbox.trace_parent` and `audit_events.trace_id` (contract step after M0.5.1); Down re-adds them empty and preserves request IDs.
- `FS` embeds all SQL files for the Postgres migration provider.
- `20261003000001_platform.sql` creates `outbox` and `audit_events`.
- `20261003000002_identity_registry.sql` creates the six identity/registry tables and their constraints.
- `20261005000001_vault_aad_version.sql` expands the AAD version constraint to permit version 3; Down intentionally retains that expansion and all encrypted data.
- `task migrate` applies pending migrations through Compose.
- `core migrate status` reports applied and pending migration versions.
- `20261015000001_org_settings_version.sql` adds `organizations.settings_version` (positive bigint, default 1); Down removes it.
- `20261017000001_agents_chat.sql` creates `agents`, `conversations`, `messages`, `runs` (one `running` run per conversation, `uq_runs_one_active`) and `run_steps`, all tenant-scoped (children reference their parent by `(parent_id, tenant_id)` so a row cannot name another tenant's parent), and adds `models.capabilities_edited`; Down drops them and the column.
- `20261018000003_runs_lease.sql` adds `runs.lease_owner`, `lease_token`, `lease_until` (the chat run lease, amendment W5) and `request_id` (the X-Request-Id of the chat request, W9), plus the index `runs_conversation_started` for the latest-run lookup; Down drops them.
- `20261019000001_runs_model_locale.sql` adds `runs.requested_model_id` (the composer's model for the run, B2-8; no foreign key, models are platform rows) and `runs.locale` (`vi`|`en`, B2-9), which the worker reads to pick the model and word status labels; Down drops them.
- `20261021000001_llm_usage_budget.sql` creates the cost ledger `llm_usage` (unique `call_key`, NULL `cost_usd` = unknown), `budget_limits` and `budget_overrides` (UTC day) and adds `runs.cost_usd`; Down drops them.
- `20261031000001_budget_limits_org_caps.sql` (M6 6.2-5) makes `budget_limits.daily_usd` and `run_usd` nullable (an org may cap only the day or only the run, or clear a cap; NULL = no cap) and adds `budget_limits_platform_caps_set`, which keeps the platform row (`tenant_id = 'default'`) complete. Down drops the constraint, deletes the rows that hold a NULL cap (org rows only) and restores NOT NULL; complete rows and the platform row survive. Verified up, down and up again on a throwaway container by `tests/integration/budget_org_test.go`.
- `20261018000001_conversations_retention_index.sql` indexes `conversations.updated_at` for the cross-tenant inactivity purge; Down removes the index.

## Dependencies
- Uses: Go embed and Postgres SQL, interpreted by Goose.
- Used by: `cmd/core` and platform Postgres integration tests.

## Run & test
Add a file YYYYMMDDHHMMSS_<name>.sql with -- +goose Up and -- +goose Down, then run task migrate. Each migration must run up and down in dev.

```bash
# From the repository root:
task migrate
# Outside Docker, export the required CORE_* process variables first:
cd backend-core
go run ./cmd/core migrate status
go run ./cmd/core migrate down
go run ./cmd/core migrate up
go test ./internal/platform/postgres/... -count=1
```
The migrate command defaults to up. Down rolls back the latest migration.
A migration error causes the command to exit unsuccessfully.

## Conventions
Name files in monotonically increasing timestamp order.
Never edit an applied migration: add a new migration instead.
Breaking schema changes follow expand/contract: add columns, write both,
backfill, switch readers, then remove obsolete columns in a later migration.
Keep development seeds separate from schema migrations.

## Common failures
- SQL failure: the migration returns an error; inspect the unapplied SQL.
- Missing database configuration: set the required core environment variables.
- Down removes one migration at a time. From the latest schema, the first Down removes the outbox traceparent column; subsequent Downs eventually restore empty trace columns and remove request id columns, AAD expansion, tenant defaults and hardening constraints. The sixth and seventh Down remove identity/registry and platform tables and their data. Use only on disposable dev data.

`20261004000001_identity_hardening.sql` upgrades already deployed identity tables with the composite session/user tenant foreign key and a vault AAD format marker. Original migrations remain unchanged. Down restores the old FK while retaining `aad_version` to prevent ciphertext misclassification; Up is safe after Down. After a secret is resealed, old application binaries require an encrypted-data backup to roll back.

**AAD downgrade is irreversible by SQL alone.** Migration Down does not reseal
version 2 ciphertext: database migrations cannot access the vault master key.
An old application binary that uses UUID-only AAD cannot decrypt those rows.
Before rolling back the binary, restore a pre-upgrade encrypted-data backup or
run an authenticated reseal procedure with the master key. Keep the current
binary when exercising schema Down/Up; the format marker remains intact.
`TestHardeningUpDownUpPreservesSeededBoundCiphertext` verifies seeded version 2
data remains decryptable after schema Up/Down/Up, and migration-status tests
verify the new tenant migration is applied and rolled back independently.

Version 3 uses length-prefixed AAD; the new migration keeps the version 3 check on Down because narrowing it would invalidate existing rows. An older binary that only reads version 2 also needs a backup or authenticated reseal before downgrade. `TestStructuredAADMigrationUpDownUpPreservesVersionThree` checks expansion, marker/data preservation and rejection of unknown versions across Up/Down/Up.

20261018000002_outbox_traceparent.sql adds the nullable W1 traceparent column to the transactional outbox. TestOutboxTraceparentMigration_UpDownUp verifies the column on a disposable Postgres testcontainer.

20261021000002_run_steps_detail.sql adds the non-null metadata-only `run_steps.detail` jsonb field; `TestRunSteps_DetailRoundTripsAndDefaultsToEmptyObject` verifies its defaults and Up/Down/Up cycle on a disposable Postgres testcontainer.

20261029000001_eval_candidates.sql creates `eval_candidates` (M6 6.1-7: a labelled copy of one answered turn for the eval dataset), unique per `(tenant_id, user_id, run_id)`, with composite foreign keys to `conversations (id, tenant_id)` and `runs (id, tenant_id)` that cascade, so deleting a conversation or the retention purge removes its candidates. Down drops the table. `TestCandidates_TheMigrationDownDropsTheTable` verifies Down and Up on a disposable Postgres testcontainer.

20261031000002_cleanup_core_roles deletes embedding/rerank assignments across tenants and removes those keys from agents.model_overrides, preserving vision and other pins. It narrows model_roles_role_check to chat.default/chat.fast/vision/decision. Down restores the original six-role constraint without recreating deleted data. Up/down/up is tested on disposable Postgres.

20261031000004_tool_approvals.sql adds tool approval (M3a 3a.3-3): `runs.status` gains `awaiting_approval` (a run parked on an `ask` tool) and `resumed` (a parked run whose decisions were consumed), `runs.pending_approval jsonb` (the parked model messages) and `runs.resumed_from_run_id` (composite FK `(id, tenant_id)`, `ON DELETE SET NULL (resumed_from_run_id)`), and the `approvals` table (one row per `(run_id, tool_call_id)`, composite FKs to runs, conversations and tools so a row never crosses tenants). `uq_runs_one_active` still covers only `running`, so a conversation may start a run while another is parked. Down drops `approvals`, turns parked runs into `cancelled` and resumed runs into `completed` (both clearing `pending_approval`), then restores the four-status constraint. Up/down/up is tested on disposable Postgres (`approval_migration_test.go`).

20261031000003_custom_apps.sql creates the Custom App registry (M3a 3a.1-2): `apps` (soft-deleted, unique live slug per org, never owned by the `default` tenant), immutable `app_versions` (UPDATE trigger raises; `(app_id, version)` unique), `tool_sources` (one per app today, `mcp`/`composio` kinds reserved for M3b), `tools` (policy `auto|ask|off` and `public` survive versions) and `agent_tool_sources` (per-Agent enablement). Every child row pins its tenant with composite foreign keys, so a row naming another org's parent is an FK error; `apps.active_version_id` is a deferred composite FK on `(active_version_id, id, tenant_id)`, which also rejects another app's version within the same org. It also adds the partial index `idx_audit_events_tool_calls` for the tool-call audit feed. `TestCustomAppMigration_*` verifies immutability, tenant checks, active-version ownership and deferred activation, cross-tenant rejection and Down/Up on a disposable Postgres testcontainer.

20261102000002_mcp_tool_missing.sql adds `tools.missing boolean NOT NULL DEFAULT false` (M3b 3b.2-3): a sync that no longer lists an MCP or Composio tool marks its row missing instead of deleting it, so the operator's policy is remembered, the next sync tells "newly missing" from "still missing" (one `tool.missing` audit row, not one per sync), and the toolset never offers it. Down drops the column. Up/down/up is covered by `TestMigrations_MCP_DownAndUpAgain` on disposable Postgres. OAuth tables are introduced by `20261102000003_mcp_oauth.sql`.

20261102000001_mcp_composio.sql adds the M3b tool sources (index R2): `mcp_servers` (one per `tool_sources` row of kind `mcp`; soft-deleted, unique live slug per org, never owned by the `default` tenant, `transport`/`auth_kind`/`status` checks, `header_name` set exactly when `auth_kind = 'header'`, optional `secret_id`) and `composio_connections` (one row per org, keyed by `tenant_id`; the table exists even while the Composio feature is gated). Both pin their tenant with a composite foreign key to `tool_sources (id, tenant_id)` that cascades, so deleting the source removes the server or connection and its `tools`. `tools` gains `description`, `input_schema` and `annotations` (NULL for App tools, which keep reading their manifest version), `needs_review` (default false) and the partial index `idx_tools_needs_review`. OAuth tables arrive with 3b.4. Down drops the new tables and columns and deletes `mcp`/`composio` source rows (their tools cascade). `TestMigrations_MCP_*` verifies constraints, cascades, defaults and Down/Up on a disposable Postgres testcontainer (`migrations_mcp_test.go`).

20261103000001_widgets.sql adds the public widget schema (M7 7.1-3, index R2): `widgets` (one per Agent, unique `public_key`, `allowed_origins` default empty, `citation_visibility`/`identity_form`/`locale` checks, optional `daily_usd`/`visitor_daily_usd` caps, `retention_days` 1..3650, never owned by the `default` tenant) and `widget_visitors` (`vis_` + 22 base62 id, credential hash only). `conversations.user_id` becomes nullable and gains `channel` (`app` default | `widget`), `widget_id` and `visitor_id`; `ck_conversations_channel_owner` demands a user and no visitor for `app`, and a visitor plus widget and no user for `widget`. All links are composite foreign keys on the tenant (a conversation cannot name another widget's visitor) and cascade. `llm_usage` gains `widget_id` and `visitor_id` with deliberately no foreign key, so erasing a visitor or purging conversations never deletes cost rows. Down raises when a widget conversation exists, otherwise drops the new columns and tables and restores `user_id NOT NULL`. `TestWidgetMigration` verifies constraints, refusal, Down and Up again on a disposable Postgres testcontainer. The app conversation list now filters `channel = 'app'`.

20261116000001_agent_mcp_keys.sql adds the Agent MCP server schema: `agent_mcp_keys` (one row per bearer key of an Agent, `key_hash` SHA-256 unique, 8-character `key_prefix`, optional `rate_per_minute` 1..600, `daily_cap_usd` > 0, `expires_at`, `revoked_at`, `last_used_at`; `UNIQUE (agent_id, name)`; composite FK to `agents (id, tenant_id)` with cascade; tenant `default` never owns a key), `conversations.mcp_key_id` with a composite FK `(mcp_key_id, tenant_id)` and `ck_conversations_channel`/`ck_conversations_channel_owner` extended with channel `mcp` (user, visitor and widget NULL, key required), and `llm_usage.mcp_key_id` without a foreign key so cost rows outlive a key. Down refuses while an `mcp` conversation exists; `TestAgentMCPKeysMigration` runs up, down and up on a throwaway container.

## Platform Composio credential

The platform key replaces per-org vault credentials (FB-4b). Configuration and migration behavior: [Composio service](../internal/composio/service/README.md#platform-composio-credential-2026-11-05).

`20261113000001_unaccent_search.sql` enables `public.unaccent` and adds the immutable, explicit-dictionary `public.f_unaccent_fold(text)` for case/accent-insensitive source-picker search, including Vietnamese đ/Đ → d. Down drops the wrapper and retains the shared extension because it may predate this migration or have other consumers. Dictionary rule changes require rebuilding any future expression indexes.


## Organization deletion

20261113000010_organization_delete.sql adds deleting status, platform billing snapshots, and a tenant write fence that serializes with the org row. Its down migration removes only these additions; rollback evidence must use a throwaway database, never the shared dev DB.

The lifecycle status remains in 20261113000010; the billing snapshot and tenant write fence are a separate expand migration 20261113000011_organization_delete_storage.sql. This supports shared dev databases that applied the earlier status-only migration while implementation was underway, without rolling them back.


## Organization restore window (2026-11-14)

20261114000001 adds organization soft-delete/deadline/purge-start timestamps and partial active-name uniqueness. 20261114000002 extends the tenant fence to late DELETEs during the restore window; purge deletes remain permitted after the durable start marker. Downs are tested only in disposable databases.

## Chat attachments (2026-11-22)

20261122000001 adds `chat_attachments` (no status: ragx owns it; no foreign key on `conversation_id`, because an upload precedes its conversation) with the org fence trigger, and the trigger `mark_conversation_attachments_deleted` on `conversations`, which marks a deleted conversation's attachments for the purge job in the same statement. Down drops both and the table; `TestChatAttachmentsMigration` runs down and up on a throwaway container.

## Agent attachment policy (2026-11-23)

20261122000002 adds `agents.attachment_policy text NOT NULL DEFAULT 'auto'` with `ck_agents_attachment_policy` (`auto`, `always_extract`, `native_when_supported`), so every existing Agent reads `auto`. Down drops the check and the column; `TestAgentAttachmentPolicyMigration` runs down and up on a throwaway container.

## Google connection and KB sources (2026-11-23)

20261122000003_google.sql adds `google_connections` (one row per org, keyed by `tenant_id`; vault secret ids for the access and refresh token, `status` connected|revoked), `google_oauth_states` (pending authorization: state, user, vault-sealed PKCE verifier) and `kb_sources` (a Drive Doc or Sheet linked to a ragx KB, unique per `(tenant_id, kb_id, drive_file_id)`, no foreign key on `kb_id` because the KB lives in ragx). All three reference `organizations` with cascade, refuse the `default` tenant and carry the org deletion fence trigger. Down drops them in reverse. `TestGoogleMigration` runs up, down and up on a throwaway container.

## User kinds and org members (2026-12-06)

20261206000001_members.sql adds `users.kind` (`platform_admin` | `member`; added nullable, existing rows backfilled to `platform_admin`, then `NOT NULL` + `ck_users_kind` with **no default**, so every insert names its kind), `users.google_sub` (unique where not null) and makes `users.password_hash` nullable (`ck_users_member_without_password`: only a member may lack it). It also adds `org_members` (RBAC spec §7.1): one row per `(tenant_id, email)` with the normalized `permissions text[]`, `status` invited|active, invite expiry, mail status, an index on `user_id` and one on `email` (sign-in looks invites up across orgs), the `default`-tenant refusal and the org deletion fence trigger. Member removal never deletes the `users` row (conversations cascade from it). Down drops `org_members` and the user columns, but **refuses while a password-less user exists**, because restoring `NOT NULL` would otherwise force deleting members and their conversations. `TestMembersMigration` covers backfill, constraints, the refused down, and up/down/up on a throwaway container.

## Widget page sessions (2026-12-06)

20261206000002_widget_session_id.sql adds `conversations.widget_session_id uuid NULL` and the partial index `idx_conversations_widget_session (widget_id, widget_session_id)`. New widget conversations store the page session of the visitor token (`sid`); rows from before stay NULL and no page session matches them, so they are never publicly readable again (the operator side ignores the column). Down drops the index and the column and keeps every row.
