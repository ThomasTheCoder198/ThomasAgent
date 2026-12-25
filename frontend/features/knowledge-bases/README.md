# features/knowledge-bases

## Purpose

The operator's Knowledge Base screens for one organization: the KB list, a KB's documents with upload, download,
retry and delete, and the stations that stand in for them while ragx has not prepared the org. Ragx owns the data;
this module only speaks to it through core. The document preview opens in the chat's Evidence panel (`features/chat/evidence`), which reads `RAGX_PATHS.preview`.

## Entry points

- `contract.ts` — `RAGX_PATHS` (every KB/file URL), `kbPage`, `fileStatuses`, `FINAL_FILE_STATUSES`, the polling and paging constants and `ORG_PENDING_MAX_REFRESHES`. Types come from `@/lib/ragx/types` (generated from `contracts/openapi/ragx.v1.yaml`), never hand-written.
- `upload-rules.ts` — `checkUpload` (extension, empty, 50 MB) mirroring `contracts/kb-upload.json`; `upload-rules.test.ts` fails when they drift.
- `upload.ts` — re-exports the shared `lib/storage` leg (`postToStorage`, `StorageUploadError`); `presignUpload`, `postToStorage`, `confirmUpload`, `fetchDownloadUrl`, `StorageUploadError`.
- `useUploadQueue.ts` — sequential queue `{ items, add, cancel, retry, dismiss }` with per-step retry.
- `useFiles.ts` — paging, `upsert` / `remove`, and polling while a file is in flight.
- `server.ts` — page loaders returning `KbLoad<T>` (`notFound`, `serviceDown`, `requestId`); `api.ts` — client mutations.
- `layout.ts` — `PAGE_COLUMN` (the `max-w-5xl` content column with the 16/24/32px gutters) and the Thinking Orb sizes (32 for the org status block, 20 inside a badge).
- `components/` — `KbPageHeader` (the detail screen's header with back link and meta row, plus its skeleton; the list uses the shell `PageHeader`), `KnowledgeBaseList`, `KnowledgeBaseHeader` (the detail header with Rename and Delete), `KnowledgeBaseDialogs` (`NewKnowledgeBaseButton`, create/rename), `KnowledgeBaseSkeletons` (the two `loading.tsx` screens), `FileList`, `FileRow`, `FileStatusBadge`, `UploadRow`, `UploadDropZone`, `OrgStatusStation`, `LoadFailure` (`ServiceUnavailable` and the inline `LoadFailure`).
- Routes: `app/(workspace)/orgs/[orgId]/layout.tsx` (404 for an unknown org; `OrgStatusStation` while the org is not `ready`), `.../knowledge-bases` and `.../knowledge-bases/[kbId]`; `/knowledge-bases` redirects to the current org's list.

## Data path

Every call goes to `/api/v1/orgs/{orgId}/apps/ragx/<ragx path without /v1>` (core's generic app proxy) through the
existing `/api/v1` rewrite. All of it is JSON: no file bytes pass through Next or core, and there is no Next route
handler for uploads. Ragx deletes answer 204, which `apiFetch` resolves as `undefined`. Core forwards only
`Content-Type`, `Idempotency-Key`, `Accept-Language` and `X-Request-Id`.

## Upload: three steps, retried at the step that failed

1. **Presign** (`POST .../uploads`, `{ name, sizeBytes }`) returns a ticket: the storage URL, policy fields and `expiresAt`.
2. **Storage**: XHR `POST` of the policy `fields` (first) and `file` (last) straight to MinIO, with progress and cancel, no cookie, CSRF or request id.
3. **Confirm** (`POST .../files/{id}/confirm`) is idempotent by file id, so there is no `Idempotency-Key`.

Retry resumes where it failed: it presigns again only when there is no ticket or it has expired, posts the bytes again
when the storage step failed or confirm answered `VALIDATION_FAILED` on `file` (`MISSING`, `SIZE_MISMATCH`), and otherwise
confirms again (a confirm retry always confirms its own ticket's file, even if the ticket has expired). A row shows
Preparing, then byte progress, then Finishing. Failures: presign and confirm are `ApiError`s with a request id; the
storage step is a `StorageUploadError` with the S3 code and **no request id** (MinIO has none). The shared `lib/storage` (`post.ts`, `errors.ts`, `useStorageFailureText.tsx`, also used by chat attachments)
maps it (S3 code, else HTTP status) to one of `storage.*` (size mismatch for `EntityTooLarge` or `EntityTooSmall`, link denied or expired, timeout,
busy, storage fault, unreachable, interrupted, otherwise refused); `FileList` announces it in an error toast titled
with the file name. A presign or confirm failure is announced by the shared error toast (`useNotify().error`: the
catalog message, the request id for 5xx). In both cases the row repeats the failure quietly (no second `role=alert`)
beside Retry and Dismiss (P-F17, owner 2026-10-14). A finished upload toasts `kb.toast.uploaded`.
An abort the user did not cause is `INTERRUPTED`; the user's Cancel is never a failure. Files that fail the
client check (type, size, empty) never reach the network, so no toast fires: their row is the alert, and offers
Dismiss only.

## Mutations and toasts

Create, rename, delete (KB and file), retry (file and org) and upload all report through `useNotify()`: a success
toast from `kb.toast.*`, and `notify.error(err)` for a failure. The only failure that stays on screen is a taken KB
name (a field error in the dialog, where the operator is typing it); delete dialogs stay open after a failure so the
operator can retry. Org Retry toasts success only when provisioning answers `ready`; a `failed` answer is the
station itself after the refresh.

## Download and row actions

A button calls `GET .../download-url` through the proxy and then `window.location.assign(url)`. The URL is presigned
by ragx with `attachment` and `application/octet-stream`, so the browser saves the file without leaving the page.
From `md` a row's Download, Retry (failed files) and Delete are inline icon buttons; below `md` they fold into one
DropdownMenu named `kb.fileActions`. The two sets are switched by CSS (not a media-query hook), so the server render
is right on phones too; the delete dialog returns focus to the menu button because the menu item is gone.

## Polling and states

While any file is outside `FINAL_FILE_STATUSES` (`ready`, `failed`, `degraded`) and the tab is visible, the first page is
re-read every `KB_POLL_INTERVAL_MS`. A failed poll keeps the last rows and shows an inline notice with the request id
(a read, not a mutation, so no toast).

File status is a Badge (`FileStatusBadge`): ready and `degraded` are the success tint (a degraded file adds the
"parsed locally" note beside the badge, because the pill clips), failed is the destructive tint with the error code in
mono, parsing to indexing are the secondary badge with the step and a 20px `working` Thinking Orb (agent work), and
`pending` is the same badge without an orb.

Loading: both routes have `loading.tsx` skeletons shaped like the header and rows (`KnowledgeBaseSkeletons`, announced
once as a status). Errors: a 404 is the app's not-found page; a status >= 500 (decided by status, never by the code
`RAGX_UNAVAILABLE`, because core shows 5xx as `INTERNAL_ERROR`) replaces the whole page with `ServiceUnavailable`
(retryable, request id in mono, one heading); any other refusal shows `LoadFailure` under the header.

Org stations: `pending` shows a 32px Thinking Orb in a centred block and refreshes at most `ORG_PENDING_MAX_REFRESHES`
times (about a minute); then the orb becomes a static clock mark with the stalled copy, and only then does Retry
appear. `failed` shows a destructive mark, the code in mono and Retry at once. Retry calls `retryOrganization`
(synchronous) and refreshes.

## Dependencies

- Uses: `features/orgs` (`getOrganization`, `retryOrganization`, `orgHome`), `features/shell` (`PageHeader`, `MenuButton`, `EmptyState`, `RouteStatus`), `components/ui`, `components/lines`, `lib/api`, `lib/notify`, `lib/ragx`, `lib/validation`.
- Used by: the `app/(workspace)/orgs/[orgId]` routes and the sidebar's Knowledge Base entry.

## Run & test

```bash
cd frontend
npx vitest run features/knowledge-bases lib/api
npm run dev:mock   # fake core with the proxy routes and a fake S3 on :8787
npm run e2e -- e2e/knowledge-bases.spec.ts
```

## Common failures

- The upload row fails with `NETWORK` / status 0 → the browser could not reach MinIO (CORS or the public endpoint) → check `MINIO_API_CORS_ALLOW_ORIGIN` and `RAG_S3_PUBLIC_ENDPOINT`.
- The upload row shows `EntityTooLarge` or `EntityTooSmall` → the file's size changed after presign, or `sizeBytes` was edited → pick the file again.
- Confirm says `MISSING` → the bytes never reached storage; Retry posts them again.

KB rename uses the generated name-only KnowledgeBaseRename transport type; create accepts the optional describeImages snapshot while existing name-only forms use the server default.

KbPageHeader uses the shared shell Breadcrumb for its index ancestor.

## Tabs and connectors (owner 2026-11-23)

`/orgs/{orgId}/knowledge-bases` has two page tabs, kept in the URL: the list (default) and `?tab=connectors` (`tabs.ts`, `components/KbTabs.tsx`). The New KB button shows on the list tab only; the connectors tab does not fetch the list. `connectors/registry.ts` is the array of connector descriptors (Google Drive today); `connectors/ConnectorsList.tsx` renders one ruled row per entry, the descriptor's `Body` supplies the connection UI. Link to it with `connectorsHref(orgId)`.
