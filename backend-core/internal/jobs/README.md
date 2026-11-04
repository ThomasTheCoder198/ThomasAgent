# jobs

## Purpose
The org-scoped Jobs API (M4.2): the org's failed background jobs (dead letters) from core's own `chat.runs.dlq` and from
ragx's ingest and KB purge queues, replay and discard for them, and the org's file ingest summary. It reads and writes no
queue itself beyond core's own DLQ (through `platform/jobs.DeadLetters`) and does not decide how a job runs again: ragx
replays its entries, core never re-executes a run (R9).

## Entry points
- `controller/jobs_controller.go`: `JobsController` serves four routes mounted by `cmd/core/routes.go` behind
  `RequireSession` and `RequireOrg` (paths are the controller's `DeadLettersPath`, `ReplayDeadLettersPath`,
  `DeadLetterPath`, `IngestSummaryPath`):
  - `GET /api/v1/orgs/:orgId/jobs/dead-letters` → one `DeadLetterSourceList` per source;
  - `POST .../jobs/dead-letters/replay` with `{source, entryIds}` → `{replayed}`;
  - `DELETE .../jobs/dead-letters/:source/:entryId` → 204;
  - `GET .../jobs/ingest-summary` → `IngestSummary`.
  It maps the path and body to service arguments and writes DTOs; it never calls a repository or client.
- `service/dead_letter_service.go`: `DeadLetterService` (`List`, `Replay`, `Discard`, `IngestSummary`) over two small
  interfaces it declares itself, `CoreDeadLetters` (`platform/jobs.DeadLetters`) and `RagxJobs` (`platform/ragx.Caller`).
- `dto/dead_letter.go`: the camelCase wire shapes (contract `DeadLetter`, `DeadLetterSourceList`, `DeadLetterReplay`,
  `IngestSummary`) and `ReplayRequest.ToSelection`.
- `model/dead_letter.go`: the sources (`core:chat.runs`, `ragx:thomas.ingest.requested`,
  `ragx:thomas.kb.purge.requested`), `DeadLetter`, `SourceList`, `ReplaySelection`, `IngestSummary`.

## Dependencies
- Uses: `platform/jobs` (core DLQ), `platform/ragx` (scope `jobs:admin`), `platform/audit`, `platform/tenant`,
  `platform/requestid`, `conversation/model` (the `chat.runs` stream name and job payload), named errors.
- Config: `CORE_JOBS_DEAD_LETTER_PAGE_LIMIT` (default 100): the most entries listed per source; `CORE_JOBS_DEAD_LETTER_SCAN_LIMIT` (default 2000, at least the page limit): the maximum core DLQ entries read per request. Entries older than the scan window are not listed.
- Used by: `cmd/core` (wiring), the Jobs screen in Settings (4.2-5).

## Run & test
```bash
cd backend-core
go test ./internal/jobs/... ./internal/platform/jobs/... ./internal/platform/ragx/... -count=1
go test ./tests/integration -run 'TestJobs' -p 1 -count=1
```
The Redis and integration tests start containers; on the Windows host set `DOCKER_HOST`,
`TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE` and `TESTCONTAINERS_RYUK_DISABLED=true` first.

## Conventions
- **Tenancy (rule 11).** The org is the tenant in ctx (`RequireOrg`), never a path or body value. Core entries are
  filtered by their stored `tenant_id`; core's delete checks that field and `XDEL`s in one Lua step. Ragx calls sign
  `jobs:admin` with `oid` = that tenant and no `kb`. Another org's entry is `DEAD_LETTER_NOT_FOUND` (404, never 403) and
  never appears in a list. An unknown source on discard is 404 too; on replay it is `VALIDATION_FAILED`.
- **Replay (R9).** A `core:*` source is `DEAD_LETTER_NOT_REPLAYABLE` (409) before any ragx call. `entryIds` is required:
  `null` replays every entry of the org in the ragx source, a list replays exactly those, `[]` replays none. Replaying
  an entry that is gone or already replayed is ragx's `DEAD_LETTER_NOT_FOUND`.
- **A ragx outage is a state, not a failure.** `List` makes one call per selected ragx source; after an outage it skips the remaining ragx sources. When it fails with `RAGX_UNAVAILABLE` (down,
  timeout, 5xx, a rejected token) the answer is still 200: the core source is `ok` with its entries and each ragx source
  is `unavailable`, no entries, with the request id core called ragx with (ragx logs under it). Any other error, and
  every failure of core's own Redis, fails the listing. Mutations forwarded to ragx pass ragx's 4xx catalog error through;
  a ragx 5xx reaches the client as the shared 5xx body (`INTERNAL_ERROR` and the request id only, rule 4).
- **What leaves the process.** `errorCode` is `errors.CodeFromErrorText` of the stored cause (a cataloged code, else
  `INTERNAL_ERROR`); the cause text itself never leaves. `ids` carries only `runId` and `conversationId` of a core payload
  (never `userId` or anything else) and `fileId`, `kbId` of a ragx one. `failedAt` is the millisecond part of the DLQ entry
  id. An entry whose payload does not parse keeps its row with empty ids.
- **Audit.** A successful replay writes `jobs.dead_letter_replayed` and a successful discard `jobs.dead_letter_discarded`
  (target `dead_letter`, target id the source) with `{source, entryIds, count}` (`entryIds` is null for replay-all; the
  count is what ragx reported). The row is written after the mutation, outside any transaction with it: if the audit
  write fails the error is returned (the mutation already happened; the operator must know it has no audit row).
- Boundary logs and RED metrics come from the HTTP middleware and the ragx caller's instrumentation; the service adds none.

## Common failures
- A ragx source shows `unavailable` → ragx is down, slow or rejects core's token (`jobs:admin` unknown to it, or its
  `RAG_CORE_PUBLIC_KEYS` does not hold core's key) → look up the listed request id in the ragx logs.
- Replaying a core run answers 409 → by design: open the conversation and retry the run; discard the dead letter instead.
- A discard answers 404 for an entry that was listed → it was already discarded or replayed (two tabs), or belongs to
  another org.

## Pagination
`GET .../jobs/dead-letters` accepts `limit` (default/max `CORE_JOBS_DEAD_LETTER_PAGE_LIMIT`), optional `source`, and `cursor`. Without a source it returns grouped first pages, each with a nullable `nextCursor`. Select a source to follow its cursor; the response then contains only that group and repeats its next cursor in `meta.page.cursor`. A cursor requires a source. Core cursors use the shared pagination encoding of `(entryId, stream)`; ragx cursors pass through unchanged to that stream. Invalid paging returns `VALIDATION_FAILED`. The existing Settings Jobs consumer continues to read the grouped first page.
