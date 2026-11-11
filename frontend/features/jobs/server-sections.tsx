import "server-only";

import { getTranslations } from "next-intl/server";

import { JobsLinkSection } from "./JobsLinkSection";
import { SETTINGS_JOBS_ROW_INDEX } from "@/features/settings/row-index";
import { ApiError } from "@/lib/api/client";
import type { Loaded } from "@/lib/api/loaded";
import type { DeadLetterSourceList } from "@/lib/core/types";

export function safeSectionRead<T>(read: Promise<Loaded<T>>): Promise<Loaded<T>> {
  return read.catch(async (error: unknown): Promise<Loaded<T>> => {
    if (error instanceof ApiError) {
      return { ok: false, message: error.message, requestId: error.requestId };
    }
    const t = await getTranslations("errors");
    return { ok: false, message: t("generic") };
  });
}

/** Suspends only the Jobs row while the org's core → ragx dead-letter read resolves. */
export async function SettingsJobsSection({
  deadLetters: pending,
}: {
  orgId: string;
  deadLetters: Promise<Loaded<DeadLetterSourceList[]>>;
}) {
  const deadLetters = await pending;
  return <JobsLinkSection deadLetters={deadLetters} index={SETTINGS_JOBS_ROW_INDEX} />;
}
