# Chat attachments

## Purpose
Owns temporary chat file bytes, extraction and the conversation index. Core authorizes conversation ownership and supplies the signed `cv` claim; ragx uses only `oid` and `cv` from that token.

## Entry points
- `routes.router`: presign, confirm, status, markdown content, bounded image streaming, delete and copy-to-KB.
- `AttachmentService.extract`: idempotent extraction invoked by the attachment stream consumer.
- `AttachmentSearch.search`: hybrid conversation retrieval using the existing search rerank policy.
- `AttachmentIndexer`: chunks parsed blocks, embeds through the platform embedding role and the shared cache, and replaces conversation points.

## Dependencies
- Uses: Postgres `chat_attachments`, MinIO `chat-attachments`, ParseService, shared chunker/cache, registry, Qdrant and FileService.
- Used by: API, worker attachment consumer and sweeper.

## Run & test
```bash
cd ragx
uv run pytest -q tests/unit/test_attachment_extract.py tests/integration/test_attachments_api.py tests/integration/test_attachment_search.py tests/integration/test_attachment_copy_to_kb.py
```

## Conventions
Keys are `{org}/{conversation}/{attachment}`; markdown uses the same key with `.md`. Exact-size POST policies mirror KB uploads; confirm hashes bytes and transactionally enqueues `thomas.attachment.requested`. The row lock serializes extraction and deletion. A ready presign cannot overwrite an attachment. Images skip parsing. Non-images count characters in rendered markdown, including page/sheet markers; ceil(chars / attachment_chars_per_token) at or below the inline limit stays inline. Larger files are indexed without a `kb_id` payload. Reads filter live ready attachments, and every query filters both org and conversation. Copy-to-KB requires `kb:write`, `cv` and `kb`, uses MinIO server-side copy and the existing SHA256 dedup/ingest transaction. Extraction stores the rendered markdown (`key + .md`) for every non-image attachment, inline and indexed, from the document already parsed for indexing (no second parse, no extra Datalab/embedding call); `GET .../content` returns it for both modes and `markdown: null` when the object is missing (rows extracted before this, or images). Purge removes raw and markdown objects plus points; defence-in-depth expiry is 744 hours, while core owns normal 720-hour retention.

## Common failures
- `ATTACHMENT_NOT_READY`: extraction is still pending; poll status.
- `ATTACHMENT_FAILED`: inspect the catalog `errorCode`; no document content is logged. A failure that is not a catalog error is retried; after the last delivery the row is failed with `INTERNAL_ERROR` and the job sits in `thomas.attachment.requested.dlq`, where a replay extracts it again.
- `FORBIDDEN`: attachment routes require `cv` and reject `kb` except copy-to-KB.
- Missing embedding/rerank roles follow the existing registry and search error/fallback behavior.

Attachment PDFs always use the text-layer PDF router, independently of the KB-level pdf_local_first_enabled switch. A regression test with that switch disabled verifies local parsing preserves text and avoids the fake Datalab converter.

Attachment vector spaces are pinned by embedding_model_id and embedding_dims at successful indexing. Search embeds once per distinct conversation pin and merges candidates before the shared rerank policy. Role changes affect new attachments only. Deletion locks and rereads the row and removes points across all collections regardless of mode, including failed partial writes. Deploy migration 0014 before changing the embedding role: legacy indexed rows are backfilled from that role; if it was already changed, restore the original role for migration or reindex those legacy rows. Keep pinned models/providers available for the attachment lifetime.
