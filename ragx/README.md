# RAG service

## Purpose
Owns the Python RAG service foundations, API startup, and storage bootstrap.

Org provisioning accepts only a newer `settingsVersion` and returns the version held. `RAG_HTTP_KEEP_ALIVE_SECONDS` defaults to 75 seconds and must exceed core's `CORE_RAGX_IDLE_CONN_TIMEOUT` (60 seconds).

## Entry points
- `ragx serve`: starts the API.
- `ragx bootstrap`: creates storage buckets.
- `ragx migrate up|down`: applies or reverts database migrations.
- `ragx eval run --set PATH --org ORG --kb KB_ID`: scores retrieval on a golden set ([eval harness](src/thomas_ragx/eval/README.md); `task ragx:eval` runs it in the worker container).
- `ragx usage report --since 1h|7d|DATE [--until ISO] [--org ORG] [--json]`: provider spend from the `provider_usage` ledger, grouped by operation, model and cost source; unknown-cost rows are always counted beside every cost.

## Dependencies
- Uses: FastAPI, Typer, uvicorn, structlog, OpenTelemetry, Postgres, Redis, MinIO, and Qdrant.
- Used by: core service clients and deployment.

## Run & test
```bash
cd ragx
uv sync --frozen
uv run ragx serve
uv run ragx bootstrap
uv run pytest -q
uv run ruff check .
uv run ruff format --check .
uv run mypy src
```

## Conventions
Config uses `RAG_` variables with non-secret defaults in `src/thomas_ragx/platform/config.yaml`. Required secrets: `RAG_DATABASE_URL`, `RAG_VAULT_MASTER_KEY`, `RAG_CORE_PUBLIC_KEYS`, `RAG_MINIO_ACCESS_KEY` and `RAG_MINIO_SECRET_KEY`. Ragx never calls core. Process environment overrides `.env`, which overrides YAML. See the [glossary](../docs/glossary.md) for shared naming and response terms. Boundary logs omit exception text and document content.

Traces go to Phoenix on the ragx server (`deploy/ragx`). Logs stay on stdout as JSON with `request_id`, `trace_id`, and `span_id`; read them with `docker logs`. `RAG_PHOENIX_API_KEY` supplies the exporter's bearer credential and `RAG_PHOENIX_PROJECT` defaults to `thomas-ragx`. `RAG_TRACE_CONTENT` defaults to false; both CLI commands apply this policy before instrumentors start. The serve CLI installs the global tracer provider and flushes it after server shutdown.

## Common failures
- Missing credentials: supply the required RAG_ environment variables.
- Bootstrap connection failure: start MinIO and Qdrant.

Qdrant is required at API and worker runtime. Indexed readiness includes dense/BM25 vectors and preview JSON. The image sets HF_HUB_OFFLINE=1; BM25 uses a local directory and requires no model download at startup. The offline development embedding seed intentionally fails at the provider boundary and can be replayed from the DLQ.


## Organization deletion retention

DELETE /v1/orgs/{orgId} is an asynchronous, durable hard purge: 202 while pending and 404 when gone. Its signed oid must match the path; core uses only this API and never accesses ragx storage. The operator-approved sole record retained for a deleted organization is `deleted_orgs(id, created_at)`: a random core UUID and timestamp, with no name, settings, document content, credentials or user data. It blocks delayed signed provisioning from resurrecting an org. Every KB/file, manifest, jobs and tool read for a tombstoned org returns 404; the tombstone never makes an org visible.

| Storage/table | Deleted org policy |
|---|---|
| orgs | Hard delete after external cleanup |
| knowledge_bases | Purge each KB under the publication lock, then hard delete |
| kb_files | Hard delete, including upload slots and failed/deleted files |
| doc_nodes | Cascade hard delete with KB files |
| doc_blocks | Cascade hard delete with KB files |
| kb_tables | Cascade hard delete with KB files |
| idempotency_keys | Hard delete matching org_id |
| outbox | Hard delete matching org_id, including ingest/purge payloads |
| embedding_cache | Invalidate the shared derived cache; it has no tenant attribution |
| deleted_orgs | Retain only id and created_at; sole deleted-org retention |
| providers, models, model_roles, admin_users, ui_sessions, schema_migrations | Shared platform configuration/admin/migration data; no deleted-org data is retained here |
| Qdrant | Remove org-and-KB-filtered points; preserve shared collections and other orgs |
| MinIO kb-raw and kb-preview | Remove all objects under the exact org prefix, including orphans |
| Redis | Remove exact org keys and matching stream/DLQ payloads; the consumer suppresses in-flight retries after deletion |
| Phoenix | Unchanged, as specified; content capture remains controlled by RAG_TRACE_CONTENT |
