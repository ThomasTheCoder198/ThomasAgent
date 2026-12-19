"use client";

import { useTranslations } from "next-intl";
import Link from "next/link";

import { Button } from "@/components/ui/Button";
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { Loaded } from "@/lib/api/loaded";
import type { DeadLetterSourceList } from "@/lib/core/types";

import { JOBS_PAGE_PATH } from "./contract";

type Props = {
  /** Null when there is no org to count for: the row is not shown. */
  deadLetters: Loaded<DeadLetterSourceList[]> | null;
  /** Position among the Settings rows that enter together. */
  index?: number;
};

/** What was listed, and whether a source could not be read (then the count may be short). */
function summarize(lists: DeadLetterSourceList[]) {
  return {
    count: lists.reduce((sum, list) => sum + list.entries.length, 0),
    partial: lists.some((list) => list.status === "unavailable"),
  };
}

/**
 * The Settings row that leads to the failed jobs of the current org, with how many are listed. The count is what
 * core listed (its lists are bounded), so it is worded as "listed" and a source that failed to load says so.
 */
export function JobsLinkSection({ deadLetters, index }: Props) {
  const t = useTranslations("jobs.settings");
  if (!deadLetters) return null;
  const { count, partial } = deadLetters.ok ? summarize(deadLetters.data) : { count: 0, partial: false };
  return (
    <SettingsSection alignControl id="failed-jobs" title={t("title")} hint={t("hint")} index={index}>
      <div className="flex flex-col items-start gap-3">
        <Button asChild variant="outline">
          <Link href={JOBS_PAGE_PATH}>{t("open")}</Link>
        </Button>
        <p className="tabular text-muted-foreground text-sm">
          {deadLetters.ok ? t("count", { count }) : t("failed")}
        </p>
        {partial && <p className="text-muted-foreground text-caption">{t("partial")}</p>}
      </div>
    </SettingsSection>
  );
}
