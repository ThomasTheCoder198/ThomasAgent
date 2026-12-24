"use client";

import { useLocale, useTranslations } from "next-intl";

import { formatCost } from "@/lib/format";

/** Under today's spend, for either cap: that today's was raised, and the calls whose cost nobody knows (R3). */
export function BudgetStatusNotes({
  raisedToUsd,
  unpricedCalls,
}: {
  raisedToUsd: number | null;
  unpricedCalls: number;
}) {
  const t = useTranslations("budget");
  const locale = useLocale();
  return (
    <>
      {raisedToUsd !== null && (
        <p className="text-muted-foreground text-caption">
          {t("statusRaised", { amount: formatCost(raisedToUsd, locale) })}
        </p>
      )}
      {unpricedCalls > 0 && (
        <p className="text-muted-foreground text-caption">{t("statusUnpriced", { count: unpricedCalls })}</p>
      )}
    </>
  );
}
