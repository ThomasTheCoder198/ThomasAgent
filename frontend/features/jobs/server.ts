import "server-only";

import { serverFetchResult, type Loaded } from "@/lib/api/server";
import type { DeadLetterSourceList, IngestSummary } from "@/lib/core/types";

import { JOBS_PATHS } from "./contract";

/** A failed read is a value the page renders as an error, never an empty list that would read as "nothing failed". */
export const loadDeadLetters = (orgId: string): Promise<Loaded<DeadLetterSourceList[]>> =>
  serverFetchResult<DeadLetterSourceList[]>(JOBS_PATHS.deadLetters(orgId));

export const loadIngestSummary = (orgId: string): Promise<Loaded<IngestSummary>> =>
  serverFetchResult<IngestSummary>(JOBS_PATHS.ingestSummary(orgId));
