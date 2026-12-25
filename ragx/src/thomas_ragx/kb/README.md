# Knowledge Bases

## Purpose
Owns org spaces, Knowledge Bases and file storage. The org is always the App token's `oid`.

## Entry points
- `KnowledgeBaseService` provisions orgs and manages Knowledge Bases.
- `FileService` manages presigned upload (`create_upload`, `confirm_upload`), listing, deletion, retry, and download links.
- `presign.UrlSigner` signs the browser's MinIO POST policy and GET URL (`create_url_signer`, `attachment_disposition`).
- `upload.normalize_file_name` and `content_type_for` validate names and map extensions to types.
- `require_org` checks that an org space exists.
- `storage.ObjectStorage` provides MinIO access for files, including `list_objects` for the worker's sweeper.
- `file_repository.count_by_status` returns org-scoped file counts and the oldest pending file timestamp for the Jobs ingest summary; deleted rows and internal `uploading` slots are excluded.

## Dependencies
- Uses: `LLMProviderService` for the embedding role, `db.outbox` for ingest and purge jobs, MinIO for file storage and presigned URLs.
- Used by: the `/v1` API and the file routes.

## Run & test
```bash
cd ragx
uv run pytest -q tests/integration/test_kb_api.py
uv run pytest -q tests/integration/test_files_api.py
```

## Conventions
`PUT /v1/orgs/{orgId}` requires a positive `settingsVersion`. Its upsert applies name and `externalParsing` only when the incoming version is newer; the response always reports the stored version so core can recognize an older completion.

`PUT /v1/orgs/{orgId}` is idempotent and creates the default KB ("Mặc định") only on the first call. It needs the embedding role; without it, provisioning returns `LLM_ROLE_NOT_ASSIGNED` and creates nothing. `knowledge_bases.collection_name` (`kb.model.collection_name_for`, `kb_<embedding model id hex>_<dims>`) is written at KB creation and names the KB's Qdrant collection; it is internal and not part of `KnowledgeBaseResponse`. A KB owned by another org is always `KB_NOT_FOUND`. `fileCount` on a KB counts its non-deleted, confirmed files. The upload limit is 50 MB (`RAG_UPLOAD_MAX_BYTES` = 52428800, owner decision 2026-10-11) and the accepted extensions are pinned to `contracts/kb-upload.json` by `tests/unit/test_upload_contract.py`. The default KB cannot be deleted (`CONFLICT`). `POST /v1/knowledge-bases` takes an optional `embeddingDimensions` (reduced vector size, MRL). It only counts when `RAG_EMBEDDING_DIMS_OVERRIDE_ENABLED` (`embedding_dims_override_enabled`, default false) is on; with the switch off the field is ignored and the KB uses the native size. With it on: a value above the model's native size is `VALIDATION_FAILED`; a value equal to native means native; otherwise one probe embedding asks the provider for `dimensions=<value>` before the transaction, and a provider that rejects the parameter with a 4xx or returns another vector length is `LLM_MODEL_CAPABILITY_MISMATCH` and creates nothing. The KB stores `embedding_dims` = the reduced size (the snapshot), `embedding_dimensions_requested` (NULL = native) and its own collection `kb_<model id hex>_<dims>`, so it never shares a collection or cached vectors with a native KB. Ingest and search both send the KB's requested size, which keeps query and passage vectors in one space. Delete marks `deleted_at` and queues `thomas.kb.purge.requested`; the worker removes objects and rows. DTOs forbid unknown fields, so a body naming an org returns `VALIDATION_FAILED`.

Creating or renaming a KB to a name the org already uses answers `CONFLICT` with `details.fields` `name` `TAKEN`, which the dialog shows on the name field.

Ragx never receives file bytes. Upload is presign, POST, confirm (spec ragx-custom-app §14.3):
1. `POST /v1/knowledge-bases/{kbId}/uploads` with `{name, sizeBytes}` (1 to `RAG_UPLOAD_MAX_BYTES`) inserts a `kb_files` row with status `uploading` and answers `{fileId, upload: {url, fields}, expiresAt}`. The POST policy pins the key `{org}/{kb}/{file}` in `kb-raw`, a `content-length-range` of exactly `sizeBytes`, and the expiry `RAG_UPLOAD_URL_TTL` (15 min). The browser POSTs the policy fields, then the file last, straight to MinIO.
2. `POST …/files/{fileId}/confirm` checks the object: absent is `VALIDATION_FAILED` field `file` `MISSING` (the slot stays, so the browser can POST again); a different size deletes the object and answers `SIZE_MISMATCH`. Otherwise one transaction, under the KB row lock, hashes to a version and flips `uploading` to `pending` and enqueues `thomas.ingest.requested`. Duplicate content (same `sha256` in the KB) deletes the new row and object and returns the existing file. After that commit, a failing object delete is only logged (`duplicate object left for the sweep`) and confirm still answers 200; the sweeper removes the orphan later (ruling A17).
3. `GET …/files/{fileId}/download-url` answers `{url, expiresAt}`: a presigned GET valid `RAG_DOWNLOAD_URL_TTL` (60 s) that forces `Content-Disposition: attachment; filename*=UTF-8''<RFC 3986 percent-encoded NFC name>` and `application/octet-stream`, so an uploaded `.html` never renders.

An `uploading` row has no `sha256` and no `version` (a CHECK enforces it); both are set at confirm, so concurrent presigns of one name never collide on a unique index. `uploading` rows are invisible to the list, `fileCount`, retry, delete, download-url and the duplicate lookup; only confirm sees them. Confirm is idempotent by `fileId` (ruling P10): a repeat returns the same file; a folded duplicate is remembered in `idempotency_keys` (operation `confirm`) so repeating it returns the same existing file. Confirm reads the upload slot before resolving a settled file, so a concurrent settlement cannot slip between those reads and produce a false 404. Settlement locks the KB then the upload slot and writes the pending file and ingest outbox entry in the same transaction; a stale slot resolves to the winner under those locks. `Idempotency-Key` (`^[A-Za-z0-9_-]{8,128}$`) is format-checked only; confirm always answers 200. Names are NFC normalized with path parts dropped and control characters rejected (field `name`, `INVALID_NAME`); the type comes from the extension list (main spec §4.1), not the client.

The signing client takes `RAG_S3_REGION` explicitly (ruling P11): minio would otherwise ask the public endpoint for the bucket region, which the ragx container cannot reach. The public endpoint scheme decides `secure`. The worker's sweeper removes expired `uploading` slots and objects no `kb_files` row owns (see the worker README). Previews exist only after ingest writes them (M1.3); `FileService.preview_size` answers `HEAD` on the preview from a `stat`. Pagination cursors are opaque base64.

## Common failures
- `ORG_NOT_PROVISIONED` → core has not provisioned the org yet.
- `LLM_ROLE_NOT_ASSIGNED` → set the embedding role in `/ui` (dev: `ragx seed-dev`).

ObjectStorage.download_to streams a raw object to a temporary path and calculates its SHA256 in the same pass for ingest integrity.

Failed streaming downloads remove the incomplete file after the writer closes and preserve the original read/write error.

ObjectStorage.put_bytes writes generated preview JSON through a worker thread; ingestion publishes the preview before marking a file ready.

The repository lock_collection includes deleted KB rows and locks before file/node mutations. Ingest publication and purge retain this lock through external point/object writes and row finalization, preventing a completed purge from being followed by orphaned vectors.

`platform.pagination.encode_time_cursor(created_at, id)` is the stable file pagination cursor shared with KB tool document listings; the KB list cursor is `(is_default, name, id)` (`kb.service.encode_kb_cursor`).

## Figure description snapshot
`POST /v1/knowledge-bases` accepts optional `describeImages` (default false), returned by create/list/get responses. Provisioned default KBs keep false. The per-KB database column is carried into the ingest claim; the platform image-description switch must also be on. It is a creation setting; renaming preserves the snapshot. Existing frontend KB forms expose names only; no new frontend control is introduced by this backend measure.


## Organization deletion

Organization deletion marks orgs.deleting and all KBs deleted under their publication locks, then queues kind=org on the existing purge stream in the same transaction. Signed provisioning is rejected after deletion starts. deleted_orgs is a platform tombstone containing only org id/time, preventing delayed signed PUTs from recreating a purged tenant; it retains no tenant content or user data.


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


ObjectStorage.remove_prefix streams delete targets through the MinIO SDK iterator instead of materializing a huge org object list; retries safely finish a partial prefix purge.

## Chat attachments (M5)

`ObjectStorage.copy` uses MinIO server-side CopySource. `FileService.import_object` copies a trusted attachment into a fresh KB upload slot and reuses `_settle` for SHA256 deduplication, version allocation and transactional ingest publication. Attachment storage uses the separate chat-attachments bucket and attachment_key helper.

Google imports accept md/xlsx exports through ImportService, download within the configured host/size/deadline bounds, upload to raw storage, and settle through the normal SHA deduplication and version/outbox transaction. sourceRef is informational and never grants authority; tokens are header-only and never persisted.
