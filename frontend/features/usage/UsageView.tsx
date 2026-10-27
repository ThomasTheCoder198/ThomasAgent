"use client";

import { BarChart3 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useTransition, type ReactNode } from "react";

import { EmptyState } from "@/features/shell/EmptyState";
import { PageHeader } from "@/features/shell/PageHeader";
import { cn } from "@/lib/cn";
import type { UsageSummary } from "@/lib/core/types";
import { formatTokens } from "@/lib/format";

import { CostByDayChart, type DayPoint } from "./CostByDayChart";
import { costLabel } from "./cost-label";
import { dateOf, daysOf, type UsageRange } from "./usage-range";
import { UsageFilters, type FilterProps } from "./UsageFilters";
import { UsageTables } from "./UsageTables";

type Props = Omit<FilterProps, "onNavigate"> & {
  summary: UsageSummary;
  /** The server-rendered ingest section, streamed independently from the Usage summary. */
  ingestSection?: ReactNode;
};

/** The headline number and the two it is made of; no cards, a hairline under the row. */
function Figures({ summary }: { summary: UsageSummary }) {
  const t = useTranslations("usage");
  const common = useTranslations("common");
  const locale = useLocale();
  const calls = summary.byDay.reduce((sum, d) => sum + d.calls, 0);
  const input = summary.byDay.reduce((sum, d) => sum + d.inputTokens, 0);
  const output = summary.byDay.reduce((sum, d) => sum + d.outputTokens, 0);
  const total = costLabel(
    { costUsd: summary.totalCostUsd, calls },
    summary.unpricedCalls,
    locale,
    common("costUnknown"),
  );
  return (
    <div className="border-border border-b pb-6">
      <dl className="grid gap-x-8 gap-y-4 sm:grid-cols-[auto_1fr_1fr]">
        <div>
          <dt className="text-muted-foreground text-sm">{t("totalLabel")}</dt>
          <dd className="mt-1 text-[clamp(2.25rem,5vw,3rem)] leading-none font-semibold tracking-tight">
            {total}
          </dd>
        </div>
        <div>
          <dt className="text-muted-foreground text-sm">{t("callsLabel")}</dt>
          <dd className="tabular mt-1 text-xl">{formatTokens(calls, locale)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground text-sm">{t("tokensLabel")}</dt>
          <dd className="tabular mt-1 text-xl">
            {t("tokensValue", { input: formatTokens(input, locale), output: formatTokens(output, locale) })}
          </dd>
        </div>
      </dl>
      {summary.unpricedCalls > 0 && (
        <p className="text-muted-foreground mt-4 max-w-[70ch] text-sm">
          {t("unpricedNote", { count: summary.unpricedCalls })}
        </p>
      )}
    </div>
  );
}

function pointsOf(summary: UsageSummary, range: UsageRange): DayPoint[] {
  const byDate = new Map(summary.byDay.map((d) => [dateOf(d.day), d]));
  return daysOf(range).map((date) => {
    const found = byDate.get(date);
    return {
      date,
      costUsd: found?.costUsd ?? 0,
      calls: found?.calls ?? 0,
      inputTokens: found?.inputTokens ?? 0,
      outputTokens: found?.outputTokens ?? 0,
    };
  });
}

const hasNoCalls = (summary: UsageSummary) =>
  summary.unpricedCalls === 0 && summary.byDay.every((d) => d.calls === 0);

/**
 * Cost by UTC day, model and role (M4.1). The range and the org filter live in the URL, so a view can be shared
 * and the page is server-rendered; while the next numbers load the old ones stay put, dimmed (no skeleton jump).
 */
export function UsageView({ summary, range, today, org, orgId, ingestSection = null }: Props) {
  const t = useTranslations("usage");
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const navigate = (href: string) => startTransition(() => router.push(href));
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} />
      <div className="mx-auto w-full max-w-5xl px-4 pb-12 md:px-6 lg:px-8">
        <UsageFilters range={range} today={today} org={org} orgId={orgId} onNavigate={navigate} />
        <div aria-busy={pending} className={cn("transition-opacity duration-150", pending && "opacity-60")}>
          {hasNoCalls(summary) ? (
            <EmptyState
              level="h2"
              line="model"
              icon={BarChart3}
              title={t("emptyTitle")}
              body={t("emptyBody")}
            />
          ) : (
            <div className="flex flex-col gap-8">
              <Figures summary={summary} />
              <section>
                <h2 className="mb-3 text-lg font-semibold tracking-tight">{t("chartTitle")}</h2>
                <CostByDayChart points={pointsOf(summary, range)} unpricedCalls={summary.unpricedCalls} />
              </section>
              <UsageTables summary={summary} />
            </div>
          )}
        </div>
        {org && ingestSection && <div className="mt-8">{ingestSection}</div>}
      </div>
    </div>
  );
}
