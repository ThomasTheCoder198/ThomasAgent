"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { Button } from "@/components/ui/Button";
import { Field } from "@/components/ui/Field";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Input } from "@/components/ui/Input";
import { SettingsSection } from "@/components/ui/SettingsSection";
import type { Loaded } from "@/lib/api/loaded";
import type { OrgBudgetStatus } from "@/lib/core/types";
import { formatCost } from "@/lib/format";

import { ORG_BUDGET_SECTION_ID } from "./contract";
import { formatResetsAt } from "./format";
import { RaiseTodayDialog } from "./RaiseTodayDialog";
import { SpendMeter } from "./SpendMeter";
import type { UsdProblem } from "./usd-input";
import type { OrgBudgetDraft } from "./useOrgBudgetDraft";

type Props = {
  orgId: string;
  status: Loaded<OrgBudgetStatus>;
  /** The page's draft of this org's caps: like the platform caps, saved through the page's one Save bar. */
  draft: OrgBudgetDraft;
  /** Position among the Settings rows that enter together. */
  index?: number;
};

/** This org's spend today, against its own cap when it has one; the reset time and a raised cap under it. */
function OrgBudgetFacts({ status }: { status: OrgBudgetStatus }) {
  const t = useTranslations("budget");
  const locale = useLocale();
  const spent = formatCost(status.spentTodayUsd, locale);
  const reset = t("statusReset", { resetsAt: formatResetsAt(status.resetsAt, locale) });
  return (
    <div className="flex flex-col gap-2">
      {status.effectiveDailyUsd !== null && (
        <SpendMeter spentUsd={status.spentTodayUsd} limitUsd={status.effectiveDailyUsd} />
      )}
      <p className="tabular text-muted-foreground text-xs">
        {status.effectiveDailyUsd === null
          ? t("org.statusSpentNoCap", { spent })
          : t("statusSpent", { spent, limit: formatCost(status.effectiveDailyUsd, locale) })}
        {" · "}
        {reset}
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

function OrgBudgetForm({
  orgId,
  status,
  draft,
}: {
  orgId: string;
  status: OrgBudgetStatus;
  draft: OrgBudgetDraft;
}) {
  const t = useTranslations("budget");
  const errorText = useTranslations("budget.errors");
  const router = useRouter();
  const [raising, setRaising] = useState(false);
  const problemText = (problem: UsdProblem | undefined) => problem && errorText(problem);
  const busy = draft.saving || draft.clearing;
  return (
    <div className="flex flex-col gap-5">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t("dailyLabel")} hint={t("org.dailyHint")} error={problemText(draft.errors.daily)}>
          {(control) => (
            <Input
              {...control}
              type="text"
              inputMode="decimal"
              autoComplete="off"
              className="tabular"
              placeholder={t("org.noCap")}
              value={draft.values.daily}
              onChange={(event) => draft.setDaily(event.target.value)}
            />
          )}
        </Field>
        <Field label={t("runLabel")} hint={t("org.runHint")} error={problemText(draft.errors.run)}>
          {(control) => (
            <Input
              {...control}
              type="text"
              inputMode="decimal"
              autoComplete="off"
              className="tabular"
              placeholder={t("org.noCap")}
              value={draft.values.run}
              onChange={(event) => draft.setRun(event.target.value)}
            />
          )}
        </Field>
      </div>
      <OrgBudgetFacts status={status} />
      {(status.effectiveDailyUsd !== null || draft.hasSavedCap) && (
        <div className="flex flex-wrap items-center gap-3">
          {status.effectiveDailyUsd !== null && (
            <Button variant="outline" onClick={() => setRaising(true)} disabled={busy}>
              {t("raiseButton")}
            </Button>
          )}
          {draft.hasSavedCap && (
            <Button variant="ghost" onClick={draft.clear} disabled={busy} pending={draft.clearing}>
              {t("org.clear")}
            </Button>
          )}
        </div>
      )}
      {raising && status.effectiveDailyUsd !== null && (
        <RaiseTodayDialog
          effectiveDailyUsd={status.effectiveDailyUsd}
          orgId={orgId}
          // The facts and the next raise's minimum come from the server's status: read it again.
          onRaised={() => router.refresh()}
          onOpenChange={setRaising}
        />
      )}
    </div>
  );
}

/**
 * The org tab's Budget row (M6 6.2-5): this org's own daily and per-run caps, on top of the platform's. An empty field
 * is "no org cap", never a zero budget; the platform caps still apply. The draft and the Save bar belong to the page;
 * raising today's cap and clearing both caps are direct actions. Core owns every rule; this row edits and shows.
 */
export function OrgBudgetSection({ orgId, status, draft, index }: Props) {
  const t = useTranslations("budget");
  return (
    <SettingsSection id={ORG_BUDGET_SECTION_ID} title={t("org.title")} hint={t("org.hint")} index={index}>
      {status.ok ? (
        <OrgBudgetForm orgId={orgId} status={status.data} draft={draft} />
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
