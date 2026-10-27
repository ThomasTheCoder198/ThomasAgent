"use client";

import { useLocale, useTranslations } from "next-intl";

import { NO_FIGURE } from "@/features/usage/cost-label";
import { formatCostExact } from "@/lib/format";

import type { StepCostView } from "./step-view";

/**
 * A cost as the ledger knows it (R3, D6): "–" where no call was ledgered, "chưa rõ chi phí" where a call had no
 * price, and never a confident $0.00 for either. A mixed step shows the priced part and says the rest is unknown.
 */
export function CostText({ cost }: { cost: StepCostView }) {
  const t = useTranslations("inspector");
  const common = useTranslations("common");
  const locale = useLocale();
  if (cost.kind === "none") return NO_FIGURE;
  if (cost.kind === "unknown") return common("costUnknown");
  const priced = formatCostExact(cost.usd, locale);
  return cost.kind === "mixed" ? t("costMixed", { cost: priced }) : priced;
}
