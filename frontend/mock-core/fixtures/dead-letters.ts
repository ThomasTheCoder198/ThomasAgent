/** SYNTHETIC dead letters for the fake core's Jobs API: ids and times are invented, no payload text exists. */
import type { DeadLetter, DeadLetterSource } from "../../lib/core/types.ts";

export const CORE_SOURCE: DeadLetterSource = "core:chat.runs";
export const INGEST_SOURCE: DeadLetterSource = "ragx:thomas.ingest.requested";
export const PURGE_SOURCE: DeadLetterSource = "ragx:thomas.kb.purge.requested";
export const SOURCES: DeadLetterSource[] = [CORE_SOURCE, INGEST_SOURCE, PURGE_SOURCE];

const DEMO_KB_ID = "9a1c2d3e-4f50-4617-8899-aabbccddee01";

/** A DLQ entry id starts with the millisecond the entry was added, which is the job's `failedAt`. */
const entryAt = (iso: string, seq = 0) => `${Date.parse(iso)}-${seq}`;

const entry = (
  source: DeadLetterSource,
  iso: string,
  over: Pick<DeadLetter, "errorCode" | "deliveries" | "requestId" | "ids">,
): DeadLetter => ({
  source,
  stream: source.split(":")[1] ?? "",
  entryId: entryAt(iso),
  failedAt: new Date(Date.parse(iso)).toISOString(),
  replayable: source !== CORE_SOURCE,
  ...over,
});

/** What an org with failed jobs shows: one chat run (discard only), two failed ingests and one failed KB cleanup. */
export const seededDeadLetters = (): DeadLetter[] => [
  entry(CORE_SOURCE, "2026-10-24T16:42:10Z", {
    errorCode: "RUN_DEADLINE_EXCEEDED",
    deliveries: 3,
    requestId: "req_7c1e9a52-3b04-4d8e-a1f6-0b2d8c4e6f10",
    ids: { runId: "R-0098", conversationId: "c-ncc-a-b" },
  }),
  entry(INGEST_SOURCE, "2026-10-25T08:05:41Z", {
    errorCode: "INGEST_PARSE_FAILED",
    deliveries: 5,
    requestId: "req_3a8f5d10-9e72-4c4b-8d21-5e6f7a8b9c01",
    ids: { fileId: "5b7e2c90-1d34-4a68-9f12-3c4d5e6f7a81", kbId: DEMO_KB_ID },
  }),
  entry(INGEST_SOURCE, "2026-10-25T08:31:07Z", {
    errorCode: "RAGX_UNAVAILABLE",
    deliveries: 5,
    requestId: "req_91d4b6e2-0a3c-4f57-b8e9-1c2d3e4f5a62",
    ids: { fileId: "6c8f3da1-2e45-4b79-8a23-4d5e6f708b92", kbId: DEMO_KB_ID },
  }),
  entry(PURGE_SOURCE, "2026-10-24T22:15:30Z", {
    errorCode: "INTERNAL_ERROR",
    deliveries: 5,
    requestId: "req_5e2a7c93-4b18-4d60-9c3e-7f8091a2b3c4",
    ids: { kbId: "9a1c2d3e-4f50-4617-8899-aabbccddee77" },
  }),
];

/** Counts by ingest status for an org with files (the Usage page's ingest health). */
export const SEEDED_INGEST_COUNTS = { ready: 12, degraded: 1, parsing: 1, embedding: 1, failed: 2 };
export const SEEDED_OLDEST_PENDING = "2026-10-25T08:30:00Z";
