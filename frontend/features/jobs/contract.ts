import type { DeadLetterSource } from "@/lib/core/types";

const enc = encodeURIComponent;
const jobs = (orgId: string) => `/api/v1/orgs/${enc(orgId)}/jobs`;

/** The org's Jobs API (M4.2-4). A source contains `:`, so it is encoded as one path segment. */
export const JOBS_PATHS = {
  deadLetters: (orgId: string) => `${jobs(orgId)}/dead-letters`,
  replay: (orgId: string) => `${jobs(orgId)}/dead-letters/replay`,
  deadLetter: (orgId: string, source: DeadLetterSource, entryId: string) =>
    `${jobs(orgId)}/dead-letters/${enc(source)}/${enc(entryId)}`,
  ingestSummary: (orgId: string) => `${jobs(orgId)}/ingest-summary`,
} as const;

export const JOBS_PAGE_PATH = "/settings/jobs";

/** Which `jobs.sources.*` message names each queue; core's chat runs can only be discarded (R9). */
export const SOURCE_LABELS = {
  "core:chat.runs": "chatRuns",
  "ragx:thomas.ingest.requested": "ingest",
  "ragx:thomas.kb.purge.requested": "kbPurge",
} as const satisfies Record<DeadLetterSource, string>;

/** The ids a failed job names, in the order they read best. */
export const ID_FIELDS = ["fileId", "kbId", "runId", "conversationId"] as const;
