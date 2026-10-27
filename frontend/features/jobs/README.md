# features/jobs

## Purpose

Settings → Jobs (M4.2): the current org's failed background jobs (dead letters) from core's chat queue and ragx's
ingest and KB cleanup queues, with replay and discard, plus the org's ingest health. Core owns the data and the
rules (`backend-core/internal/jobs`); this module lists, confirms and calls it. It never decides whether a job can be
replayed (core's `replayable` does) and never shows a job's payload (core returns ids only).

## Entry points

- `app/(workspace)/settings/jobs/page.tsx` — the route: the org picked in the sidebar switcher, `server.ts`
  `loadDeadLetters`, then `JobsView`. A failed read is `JobsFailed` (message, request id, Retry); no org is an empty
  state. `loading.tsx` shows `JobsSkeleton`.
- `JobsView.tsx` — the page body: a note that each source lists only its most recent failures, a Reload button, one
  `DeadLetterTable` per source, and the confirmations (Replay all, Discard) in shadcn `AlertDialog`. After every
  outcome (success or error, including 404 `DEAD_LETTER_NOT_FOUND` from a second tab) it reads the list again, so the
  page ends on what core really has. Outcomes go through `useNotify`: "Đã chạy lại N job", "Đã bỏ job lỗi", or the
  catalog message (with the request id for a 5xx).
- `DeadLetterTable.tsx` — one source: heading, count, "Chạy lại tất cả" (ragx sources with entries), then a ruled list
  of entries (error code and message, ids, time and deliveries, request id; Replay for replayable entries, Discard for
  all). Core's chat runs show the note "Lượt chat không chạy lại được…" instead of a Replay button. A source whose
  read failed shows "Không tải được nguồn này" with the request id and never says "Không có job lỗi."; the other
  sources stay usable.
- `JobsLinkSection.tsx` — the Settings row that links to the page with the number of entries listed (worded "listed":
  core's lists are bounded) and a note when a source could not be read.
- `server-sections.tsx` — the Settings Jobs row and Usage ingest health server components; each awaits its ragx-backed
  read beneath a route-level Suspense boundary. Pages start those reads alongside core data and pass the promises in;
  rejected reads are converted to localized section errors before they can reject the page.
- `JobsLinkSkeleton.tsx`, `IngestHealthSkeleton.tsx` — shaped, accessible fallbacks for those two streamed sections.
- `IngestHealth.tsx` — the org's file counts by status with `FileStatusBadge` (the Usage page shows it), the oldest
  waiting file, and its own failed state with the request id instead of zeros.
- `api.ts` — `listDeadLetters`, `replayDeadLetters` (`entryIds: null` replays every entry of the source),
  `discardDeadLetter` (the source contains `:`, so it is encoded as one path segment), `getIngestSummary`. `server.ts`
  — the server-component reads. `contract.ts` — paths and source labels.

## Dependencies

- Uses: `lib/api`, `lib/core/types` (generated types), `features/knowledge-bases` (`FileStatusBadge`, `fileStatuses`),
  `features/inspector/step-view` (catalog message for an error code), `features/orgs/server`, `features/shell`,
  shadcn `Button`, `AlertDialog`, `Skeleton`, `InlineAlert`.
- Used by: `app/(workspace)/settings/jobs`, `features/settings` (the link row), `features/usage` (the ingest section).

## Run & test

```bash
cd frontend
bun run test -- features/jobs
bunx playwright test e2e/inspector-jobs.spec.ts   # against `bun run dev:mock`
```

## Conventions

- Mutations send the CSRF header through the shared client. A ragx 5xx on a mutation reaches the web as 503
  `INTERNAL_ERROR` with a request id (there is no `RAGX_UNAVAILABLE` code): the generic message and the id are shown.
- The page never claims there are no more failures beyond what was listed.

## Common failures

- Both ragx sources say "Không tải được nguồn này" → ragx is down or rejects core's token; look up the shown request id
  in the ragx logs. Core's chat runs still list.
- Replay or Discard answers "Không tìm thấy job lỗi này." → another tab already replayed or discarded it; the list
  reloads itself.
