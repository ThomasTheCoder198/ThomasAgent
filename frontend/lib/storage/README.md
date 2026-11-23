# lib/storage

## Purpose

The browser → object storage leg shared by KB uploads and chat attachments: a presigned S3 POST with progress and
cancel, and what its failures mean. It knows nothing of KBs or conversations; the caller presigns and confirms.

## Entry points

- `post.ts` — `postToStorage(ticket, file, onProgress, signal)` (XHR, policy fields first, no cookie/CSRF/request id),
  `StorageUploadError`, `NETWORK_CODE`, `INTERRUPTED_CODE`, `StorageTicket`.
- `errors.ts` — `storageProblem(error)` maps the S3 code (else HTTP status) to `STORAGE_PROBLEMS`.
- `useStorageFailureText.tsx` — the localized line from the shared `storage.*` messages, S3 code in mono.

## Dependencies

- Uses: next-intl (`storage` namespace).
- Used by: `features/knowledge-bases` (re-exported from `upload.ts` so its tests' module mocks keep working),
  `features/attachments`.

## Run & test

```bash
cd frontend
npx vitest run lib/storage features/knowledge-bases
```
