import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { BudgetLimits, BudgetRaise, BudgetStatus } from "@/lib/core/types";

import { BUDGET_PATHS } from "./contract";

export const getBudget = (locale: Locale) => apiFetch<BudgetStatus>(BUDGET_PATHS.budget, { locale });

export const updateBudget = (limits: BudgetLimits, locale: Locale) =>
  apiFetch<BudgetStatus>(BUDGET_PATHS.budget, { method: "PUT", body: JSON.stringify(limits), locale });

/** Core refuses a raise that is not above the cap in force (`VALIDATION_FAILED` on `dailyUsd`). */
export const raiseToday = (dailyUsd: number, locale: Locale) => {
  const body: BudgetRaise = { dailyUsd };
  return apiFetch<BudgetStatus>(BUDGET_PATHS.raiseToday, {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
};
