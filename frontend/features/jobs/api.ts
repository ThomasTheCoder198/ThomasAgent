import { defaultLocale, type Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type {
  DeadLetterReplay,
  DeadLetterReplayed,
  DeadLetterSource,
  DeadLetterSourceList,
  IngestSummary,
} from "@/lib/core/types";

import { JOBS_PATHS } from "./contract";

/** One list per source; a source that could not be read is `unavailable` inside a 200, not an error. */
export const listDeadLetters = (orgId: string, locale: Locale = defaultLocale) =>
  apiFetch<DeadLetterSourceList[]>(JOBS_PATHS.deadLetters(orgId), { locale });

/** `entryIds: null` replays every entry of the org in that source; core sources answer 409 `DEAD_LETTER_NOT_REPLAYABLE`. */
export const replayDeadLetters = (orgId: string, body: DeadLetterReplay, locale: Locale = defaultLocale) =>
  apiFetch<DeadLetterReplayed>(JOBS_PATHS.replay(orgId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });

/** 404 `DEAD_LETTER_NOT_FOUND` when the entry is already gone (replayed or discarded in another tab). */
export const discardDeadLetter = (
  orgId: string,
  source: DeadLetterSource,
  entryId: string,
  locale: Locale = defaultLocale,
) => apiFetch<undefined>(JOBS_PATHS.deadLetter(orgId, source, entryId), { method: "DELETE", locale });

export const getIngestSummary = (orgId: string, locale: Locale = defaultLocale) =>
  apiFetch<IngestSummary>(JOBS_PATHS.ingestSummary(orgId), { locale });
