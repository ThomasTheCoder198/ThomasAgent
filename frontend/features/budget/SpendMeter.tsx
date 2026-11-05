"use client";

import { useLocale, useTranslations } from "next-intl";

import { formatCost, PERCENT } from "@/lib/format";

const FULL = 1;

/** Spend against a cap in force. The fill turns destructive only once the cap is reached. */
export function SpendMeter({ spentUsd, limitUsd }: { spentUsd: number; limitUsd: number }) {
  const t = useTranslations("budget");
  const locale = useLocale();
  const ratio = limitUsd > 0 ? spentUsd / limitUsd : 0;
  const label = t("statusSpent", {
    spent: formatCost(spentUsd, locale),
    limit: formatCost(limitUsd, locale),
  });
  return (
    <div
      role="meter"
      aria-valuemin={0}
      aria-valuemax={limitUsd}
      aria-valuenow={Math.min(spentUsd, limitUsd)}
      aria-label={label}
      className="bg-border h-1.5 w-full overflow-hidden rounded-full"
    >
      <span
        className={`block h-full rounded-full ${ratio >= FULL ? "bg-error-solid" : "bg-foreground"}`}
        style={{ width: `${Math.min(ratio, FULL) * PERCENT}%` }}
      />
    </div>
  );
}
