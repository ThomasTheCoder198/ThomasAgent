"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect } from "react";

import { Field } from "@/components/ui/Field";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Input } from "@/components/ui/Input";
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { Loaded } from "@/lib/api/loaded";
import type { BudgetStatus } from "@/lib/core/types";
import { formatCost, PERCENT } from "@/lib/format";

import { BUDGET_SECTION_ID } from "./contract";
import { formatResetsAt } from "./format";
import type { UsdProblem } from "./usd-input";
import type { BudgetDraft } from "./useBudgetDraft";

type Props = {
  status: Loaded<BudgetStatus>;
  draft: BudgetDraft;
  /** Position among the Settings rows that enter together. */
  index?: number;
};

const FULL = 1;

/** Today's spend against the cap in force. The fill turns destructive only once the cap is reached. */
function SpendMeter({ status }: { status: BudgetStatus }) {
  const t = useTranslations("budget");
  const locale = useLocale();
  const ratio = status.effectiveDailyUsd > 0 ? status.spentTodayUsd / status.effectiveDailyUsd : 0;
  const label = t("statusSpent", {
    spent: formatCost(status.spentTodayUsd, locale),
    limit: formatCost(status.effectiveDailyUsd, locale),
  });
  return (
    <div
      role="meter"
      aria-valuemin={0}
      aria-valuemax={status.effectiveDailyUsd}
      aria-valuenow={Math.min(status.spentTodayUsd, status.effectiveDailyUsd)}
      aria-label={label}
      className="bg-border h-1.5 w-full overflow-hidden rounded-full"
    >
      <span
        className={`block h-full rounded-full ${ratio >= FULL ? "bg-destructive" : "bg-foreground"}`}
        style={{ width: `${Math.min(ratio, FULL) * PERCENT}%` }}
      />
    </div>
  );
}

/** What today looks like: spend, the reset time, a raised cap, and calls whose cost nobody knows (R3). */
function BudgetFacts({ status }: { status: BudgetStatus }) {
  const t = useTranslations("budget");
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2">
      <SpendMeter status={status} />
      <p className="tabular text-muted-foreground text-xs">
        {t("statusSpent", {
          spent: formatCost(status.spentTodayUsd, locale),
          limit: formatCost(status.effectiveDailyUsd, locale),
        })}
        {" · "}
        {t("statusReset", { resetsAt: formatResetsAt(status.resetsAt, locale) })}
      </p>
      {status.todayOverrideUsd !== null && (
        <p className="text-muted-foreground text-[0.8125rem]">
          {t("statusRaised", { amount: formatCost(status.todayOverrideUsd, locale) })}
        </p>
      )}
      {status.unpricedCallsToday > 0 && (
        <p className="text-muted-foreground text-[0.8125rem]">
          {t("statusUnpriced", { count: status.unpricedCallsToday })}
        </p>
      )}
    </div>
  );
}

function useProblemText() {
  const t = useTranslations("budget.errors");
  return (problem: UsdProblem | undefined) => problem && t(problem);
}

/**
 * The run-cap notice links to `/settings#budget-guard`. The browser's own fragment scroll runs before this row exists
 * (the page streams in behind its skeleton), and Next's runs against the window, not the page's scroll container.
 */
function useScrollToAnchor() {
  useEffect(() => {
    if (window.location.hash !== `#${BUDGET_SECTION_ID}`) return;
    document.getElementById(BUDGET_SECTION_ID)?.scrollIntoView({ block: "start" });
  }, []);
}

/**
 * The platform tab's Budget guard row (D4): both caps as money fields, and today's status under them. The draft
 * and the Save bar belong to the page, so this row only draws what it is given.
 */
export function BudgetSection({ status, draft, index }: Props) {
  const t = useTranslations("budget");
  const problemText = useProblemText();
  useScrollToAnchor();
  return (
    <SettingsSection id={BUDGET_SECTION_ID} title={t("title")} hint={t("hint")} index={index}>
      {status.ok ? (
        <div className="flex flex-col gap-5">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t("dailyLabel")} hint={t("dailyHint")} error={problemText(draft.errors.daily)}>
              {(control) => (
                <Input
                  {...control}
                  type="text"
                  inputMode="decimal"
                  autoComplete="off"
                  className="tabular"
                  value={draft.values.daily}
                  onChange={(event) => draft.setDaily(event.target.value)}
                />
              )}
            </Field>
            <Field label={t("runLabel")} hint={t("runHint")} error={problemText(draft.errors.run)}>
              {(control) => (
                <Input
                  {...control}
                  type="text"
                  inputMode="decimal"
                  autoComplete="off"
                  className="tabular"
                  value={draft.values.run}
                  onChange={(event) => draft.setRun(event.target.value)}
                />
              )}
            </Field>
          </div>
          <BudgetFacts status={status.data} />
        </div>
      ) : (
        <InlineAlert title={t("loadFailed")} detail={status.message}>
          {status.requestId && (
            <p className="tabular text-muted-foreground mt-0.5 text-xs">{status.requestId}</p>
          )}
        </InlineAlert>
      )}
    </SettingsSection>
  );
}
