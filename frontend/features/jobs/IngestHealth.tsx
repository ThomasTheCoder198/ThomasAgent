"use client";

import { useLocale, useTranslations } from "next-intl";

import { InlineAlert } from "@/components/ui/InlineAlert";
import { fileStatuses } from "@/features/knowledge-bases/contract";
import { FileStatusBadge } from "@/features/knowledge-bases/components/FileStatusBadge";
import type { Loaded } from "@/lib/api/loaded";
import type { IngestSummary } from "@/lib/core/types";
import { formatDateTime, formatTokens } from "@/lib/format";

type Props = {
  summary: Loaded<IngestSummary>;
  /** The org the counts belong to (the one picked in the sidebar switcher). */
  orgName: string;
};

function Counts({ summary }: { summary: IngestSummary }) {
  const t = useTranslations("jobs.ingest");
  const locale = useLocale();
  const present = fileStatuses.filter((status) => (summary.byStatus[status] ?? 0) > 0);
  if (present.length === 0) return <p className="text-muted-foreground text-sm">{t("empty")}</p>;
  return (
    <div className="flex flex-col gap-3">
      <ul className="flex flex-wrap gap-x-6 gap-y-3">
        {present.map((status) => (
          <li key={status} className="flex items-center gap-2">
            <FileStatusBadge status={status} errorCode="" />
            <span className="tabular text-sm font-medium">
              {formatTokens(summary.byStatus[status] ?? 0, locale)}
            </span>
          </li>
        ))}
      </ul>
      {summary.oldestPendingAt && (
        <p className="text-muted-foreground tabular text-xs">
          {t("oldest", { time: formatDateTime(summary.oldestPendingAt, locale) })}
        </p>
      )}
    </div>
  );
}

/**
 * Ingest health of the current org (spec §8.6): its files by status with the same badges as the KB list. A failed
 * read says so (ragx can be down) instead of drawing zeros, which would read as an empty library.
 */
export function IngestHealth({ summary, orgName }: Props) {
  const t = useTranslations("jobs.ingest");
  const errors = useTranslations("errors");
  return (
    <section aria-labelledby="ingest-health" className="border-divider border-t pt-6">
      <h2 id="ingest-health" className="text-lg font-semibold tracking-tight">
        {t("title")}
      </h2>
      <p className="text-muted-foreground mt-1 mb-4 text-sm">{t("subtitle", { org: orgName })}</p>
      {summary.ok ? (
        <Counts summary={summary.data} />
      ) : (
        <InlineAlert title={t("loadFailed")} detail={summary.message}>
          {summary.requestId && (
            <p className="tabular text-muted-foreground mt-0.5 text-xs break-all">
              {errors("requestId", { id: summary.requestId })}
            </p>
          )}
        </InlineAlert>
      )}
    </section>
  );
}
