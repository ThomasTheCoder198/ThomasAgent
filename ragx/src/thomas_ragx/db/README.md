# Ragx database

## Purpose
Owns ragx's Postgres: the async pool, the migration runner, SQL migrations and transactional outbox writer.

## Entry points
- `create_pool`: creates a closed async pool for the app lifecycle.
- `Connection`, `transaction(pool)`: the dict-row connection type every repository takes, and one pooled transaction.
- `migrate_up`, `migrate_down`: apply or revert paired SQL migrations.
- `ragx migrate up|down --steps N`: operator commands.
- `ragx bootstrap`: runs `migrate_up` before checking storage.
- `enqueue_outbox`: writes a job in the caller's business transaction.

## Dependencies
- Uses: psycopg 3.3.6 and psycopg-pool 3.3.3.
- Used by: resources, services and bootstrap.

## Run & test
```bash
cd ragx
uv run pytest -q tests/integration/test_migrations.py
```

## Conventions
Migrations are `NNNN_name.up.sql` and `.down.sql` pairs. Never edit an applied migration; breaking changes use expand/contract (main spec §18.8). The runner holds one advisory lock and applies each migration in its own transaction. SQL files are bytes so psycopg runs multi-statement files without parameters.

Migration 0004 (`rag_pipeline`, M1.3) adds:
- `knowledge_bases.collection_name`: the KB's Qdrant collection, `kb_<embedding model id hex>_<dims>`, backfilled for existing rows;
- `kb_files` columns `parse_provider`, `parse_quality`, `page_count`, `chunk_count`, `ingest_lease_until`, `ingested_at`;
- `doc_nodes`: the document tree (one row per section, `parent_id`, `position`, `depth`, `title`, `summary`);
- `doc_blocks`: one row per normalized block with its `locator` JSON, keyed by `(file_id, block_id)` and ordered inside a node by `position`;
- `kb_tables`: table JSON (`header`, `rows`) with its locator;
- `embedding_cache`: vectors keyed by `(model_id, content_sha256, dims)` (migration 0010; the same text at two sizes is two rows), shared across orgs on purpose; it holds vectors only, never text or an org id.

The new tables reference `kb_files` with `ON DELETE CASCADE`, so purging a file removes its tree, blocks and tables.

Call `enqueue_outbox` before committing the associated business change. The worker relay publishes committed rows to Redis Streams.

## Common failures
- Advisory lock wait → another bootstrap is migrating.
- Pair missing → add the corresponding `.down.sql`.

Migration 0005 indexes doc_nodes.parent_id and kb_tables.node_id for foreign key cascade traversal during outline replacement and purge. The parent index also supports section traversal. This trades insert/storage overhead for bounded child lookup; its down migration removes both indexes.

Migration 0006 (`ingest_attempts`) adds `kb_files.ingest_attempt_id`, the fencing token of the ingest attempt holding the file (Codex I1), `kb_files.ingest_recoveries` (how often the worker sweep re-drove a stalled ingest; reset by an explicit retry), and the index `idx_doc_blocks_file_id_position` that `kb_read_section` pages on (Codex I2). Its down migration drops all three.

Migration 0007 adds `orgs.settings_version bigint NOT NULL DEFAULT 0` with a nonnegative check. Existing orgs get version 0 so the next core PUT at version 1 refreshes their settings; new provision requests carry their positive version. Its down migration removes the check and column.

Migration 0008 adds `knowledge_bases.describe_images boolean NOT NULL DEFAULT false`; existing and provisioned KBs stay off. Down drops only that column.

Migration 0015 (`provider_usage`) creates the provider usage ledger: one row per provider call, `cost_usd numeric(18,10)` with NULL = unknown (never 0), `cost_source in (provider, price_table, unknown)`, no foreign keys (a deleted KB, file or model keeps its history; org purge deletes the org's rows), indexes on `(org_id, created_at)` and `created_at` (retention). Down drops the table. `tests/integration/test_migrations.py` checks up/down/up on a throwaway database.

Migration 0010 widens the `embedding_cache` primary key to `(model_id, content_sha256, dims)`; its down deletes every row that has an earlier twin on `(model_id, content_sha256)` (earliest `created_at`, then physical order, survives) before restoring the two-column key, so a rollback loses the other sizes' cached vectors. Migration 0011 adds `knowledge_bases.embedding_dimensions_requested integer CHECK (> 0)`, NULL = the model's native size; down drops it. `tests/integration/test_kb_dimensions.py` checks both up/down/up on a disposable Postgres container, never shared dev volumes. `tests/integration/test_ingest_figures.py` checks up/down/up on a disposable Postgres container, never shared dev volumes.

Migration 0009 (drop_decision_role) deletes the unused decision assignment from model_roles. Rerank assignments and decision-capable models are unchanged. Down intentionally restores no deleted data; up/down/up is verified on disposable Postgres.


## Organization deletion

Migration 0012 adds org lifecycle state and a platform-only deleted_orgs tombstone. The org purge outbox payload uses the existing KB purge stream with kind=org; tenant identity remains in the trusted message org_id field.

## Chat attachments (M5)

Migration 0013 creates chat_attachments with tenant/conversation indexing and explicit expiry. thomas.attachment.requested is a known outbox stream. Migration up/down is verified only on a throwaway testcontainer database.

Migration 0014 pins attachment embedding model and dimensions with paired-null and positive-dimension checks and a restrictive model foreign key. Apply before changing the platform role; legacy indexed rows are backfilled from the current role. Down removes only these pins.
