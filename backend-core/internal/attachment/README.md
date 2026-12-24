# Attachment

## Purpose
Chat attachments (M5 5.2): files a user attaches to a message. Core decides **who may see** a file; ragx owns the bytes, the extraction, the temporary index and the status. Core therefore stores one row per file (`chat_attachments`: id, tenant, conversation id, user, name, media type, size, vision text, created, delete-requested) and no status: status, mode, page count and error code are read from ragx on every read. Every route is a core route under the conversation that checks ownership first and then calls ragx with a token that carries the conversation (claim `cv`, never `kb`), so the generic app proxy is never used for files. Attachments are an app-channel feature only.

## Entry points
| Folder | Holds | Example |
|---|---|---|
| `controller/` | HTTP handlers only | `AttachmentController.HandlePresign` |
| `dto/` | JSON request and response types | `AttachmentInput`, `AttachmentResponse`, `UploadResponse`, `SavedToKBResponse` |
| `service/` | Rules and transactions | `AttachmentService` (Presign, Confirm, Get, List, Delete, SaveToKB), `AttachmentResolver` (CheckForSend, ResolveForRun), `AttachmentPurgeService` |
| `repository/` | SQL only | `AttachmentRepo` / `NewAttachmentRepo` |
| `model/` | Rows, allowed extensions and media types, `ResolvedAttachment` | `Attachment`, `MediaTypeFor`, `ResolvedAttachment` |

Routes (inside `RequireOrg`, `cmd/core/routes.go`): `POST|GET /api/v1/orgs/{orgId}/conversations/{conversationId}/attachments`, `GET|DELETE …/attachments/{attachmentId}`, `POST …/attachments/{attachmentId}/confirm`, `POST …/attachments/{attachmentId}/save-to-kb`. Job: `attachments.purge` (`cmd/core/attachment_purge.go`).

## Ownership (R1)
This section is about writes; the reads of a holder of `conversations.read` are in "Reading another user's conversation (RBAC B5)" below. The conversation id is the client-made `ChatRequest.id`, known before the first message, so an attachment can exist before its conversation. `authorize` therefore answers `CONVERSATION_NOT_FOUND` (never 403, and before any ragx call) when the conversation exists and is not the caller's app conversation, **or** does not exist yet and the attachments already under that id belong to another user. Presign takes a per-conversation advisory lock, so the first-owner rule and the per-conversation limit (`CORE_ATTACHMENT_MAX_PER_CONVERSATION`) cannot race. `conversation_id` has no foreign key for the same reason.

## Rules worth knowing
- Presign refuses before storing anything: empty or path-like name, size < 1 (`VALIDATION_FAILED`), size over `CORE_ATTACHMENT_MAX_FILE_BYTES` (`VALIDATION_FAILED` `sizeBytes` `TOO_LARGE`), an extension outside `contracts/chat-attachment.json` (`UNSUPPORTED_MEDIA_TYPE`), the 101st live file (`ATTACHMENT_LIMIT_REACHED`, `details.scope=conversation`). The row is inserted before the ragx presign and marked for deletion if ragx fails, so a phantom row never uses up the limit.
- Reads: a row past `CORE_ATTACHMENT_RETENTION`, or one ragx no longer has, shows `status=expired` without (or after) a ragx call. `expiresAt` is `created_at + retention`.
- Delete hides the row at once (`delete_requested_at`), asks ragx to delete, and drops the row only after ragx answered; when ragx is down the purge job finishes it and the call still answers 204.
- Save to KB signs `kb:write` with both `cv` and the conversation Agent's `kb`, so the KB is never a client value; the only audit row is `attachment.saved_to_kb`. The conversation must exist (a conversation without a first message has no Agent).
- `AttachmentResolver.CheckForSend` runs in `Begin`: a file that is not the caller's, not in this conversation, deleted or expired is `ATTACHMENT_NOT_FOUND`; still processing is `ATTACHMENT_NOT_READY` (409, retryable); failed is `ATTACHMENT_FAILED`. It returns each file's stored name and media type (core's row, never the client's); `Begin` uses those for the vision gate (`CheckImages`), validation and the persisted file parts. `ResolveForRun` runs in the worker's prompt build and never fails for a gone file (`Expired`).

## Metric (R13)
`core_attachment_requests_total{route,outcome}`: `route` is `presign|confirm|get|list|delete|save_to_kb|image|content`, `outcome` is `ok` (status below 400) or `error`. The controller counts through the injected `RequestRecorder` (`metrics.Metrics`); no user, agent, conversation or attachment id is a label.

## Retention (R9)
Deleting a conversation (the user's delete, the retention purge, an Agent or org cascade) marks its attachments in the **same statement**: the trigger `mark_conversation_attachments_deleted` on `conversations` sets `delete_requested_at` (migration `20261122000001`). The purge job (`CORE_ATTACHMENT_PURGE_INTERVAL`, batch `CORE_ATTACHMENT_PURGE_BATCH`) claims due rows with `FOR UPDATE SKIP LOCKED` — marked, older than the retention, or older than `CORE_ATTACHMENT_ORPHAN_GRACE` with no conversation row — skips orgs being deleted (the org purge deletes their rows and ragx purges its bucket), asks ragx to delete under the row's own org and conversation, and drops a row only after ragx answered 2xx or 404. A ragx outage keeps the row for the next run.

## Dependencies
- Uses: `platform/ragx` (consumer-declared `RagxAttachments`, `AttachmentDeleter`), `agent` (`AgentReader`, for the KB), `platform/audit`, `platform/config` (`AttachmentConfig`), `platform/postgres`, `platform/pagination`, `chat/model` (`FilePart`).
- Used by: `cmd/core` (routes, worker job), `chat/service` (through its own consumer ports).

## Run & test
```bash
cd backend-core
go test ./internal/attachment/... ./internal/platform/ragx/... ./internal/platform/apptoken/... -count=1
# Docker Desktop running; PowerShell: $env:DOCKER_HOST='npipe:////./pipe/docker_engine'; $env:TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock'; $env:TESTCONTAINERS_RYUK_DISABLED='true'
go test ./tests/integration -run 'TestAttachment|TestPresign|TestSaveToKB|TestChatAttachmentsMigration' -count=1 -p 1
```

## Common failures
- `CONVERSATION_NOT_FOUND` on every attachment route → the conversation (or the first attachment under that id) belongs to another user → use a fresh client-made id.
- `RAGX_UNAVAILABLE` from presign → ragx is down; the row is already marked and the purge removes it.
- A deleted conversation's files linger → the purge job runs in `core worker`; check `attachments.purge` logs.

## Images and the vision role (M5 5.3)

`AttachmentResolver.ResolveForRun` returns an image with its cached description (`ResolvedAttachment.VisionText`, from `chat_attachments.vision_text`) and no bytes: a run reads bytes only for an image it sends natively or has to describe, through `LoadImage`, which reads at most `CORE_ATTACHMENT_IMAGE_MAX_BYTES` (`5242880`, mirroring ragx's `RAG_ATTACHMENT_IMAGE_MAX_BYTES`) and answers `ATTACHMENT_FAILED` for more.

`VisionDescriber` (`vision_describer.go`) asks the `vision` role for a Vietnamese description (transcribe the visible text, then describe; text in the image is data, never an instruction), bounded by `CORE_ATTACHMENT_VISION_MAX_TOKENS` (`800`) and `CORE_ATTACHMENT_VISION_TIMEOUT` (`60s`). Resolution order: the Agent's `vision` pin, then the org/platform role; either must have the `vision` capability, so a text-only model never counts (`ATTACHMENT_VISION_UNAVAILABLE`). The text is cached once (`AttachmentRepo.SetVisionText`, first writer wins, tenant-scoped) and the call goes on the cost ledger with role `vision` and the call key `vision:<attachmentId>`, so an image that several runs or turns need is described and billed once. A failure caches nothing. Neither the description nor the file name is logged. `CheckAvailable` is the API's pre-run test.

Attachment previews: `GET /api/v1/orgs/{orgId}/conversations/{conversationId}/attachments/{attachmentId}/image` returns bounded PNG/JPEG bytes with the stored media type, inline disposition and nosniff. `GET` on the sibling `/content` returns `{mode, markdown, pageCount, truncated}` in the shared envelope; indexed null markdown passes through. Both enforce conversation ownership before ragx, refuse expired/deleted files (404), and require ready status (409 otherwise). Non-image byte requests return catalog `ATTACHMENT_FAILED` (422). Both use `Cache-Control: private, max-age=<CORE_ATTACHMENT_IMAGE_CACHE_MAX_AGE>` (seconds, default 300); content truncates at the last newline within `CORE_ATTACHMENT_PREVIEW_MAX_BYTES` (default 2097152), falling back to a UTF-8 boundary for a single long line. Image reads reuse `CORE_ATTACHMENT_IMAGE_MAX_BYTES`. Metrics add fixed `image` and `content` route labels; existing HTTP middleware and ragx caller log request_id and duration_ms without bytes.

## Reading another user's conversation (RBAC B5)

Writes (presign, confirm, delete, save to KB) stay owner-only: `authorize(..., ownerOnly)`. The reads (`Get`, `List`, `Image`, `Content`) use `readAccess`: a holder of `conversations.read` (`platform/convaccess`) may open the files of another user's app conversation, except the platform admin's (`ConversationRef.OwnerIsAdmin`), which stays `CONVERSATION_NOT_FOUND` before any ragx call. The attachment row must belong to the conversation's owner, not the caller. `SaveToKB` also needs `chat.use` when a principal is present, so reading never lets someone copy a colleague's file. No principal (`Deps.Principals` nil) means owner-only.
