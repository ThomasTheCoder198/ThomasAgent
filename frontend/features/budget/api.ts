import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type {
  BudgetLimits,
  BudgetRaise,
  BudgetStatus,
  OrgBudgetLimits,
  OrgBudgetStatus,
} from "@/lib/core/types";

import { BUDGET_PATHS, ORG_BUDGET_PATHS } from "./contract";

export const getBudget = (locale: Locale) => apiFetch<BudgetStatus>(BUDGET_PATHS.budget, { locale });

export const updateBudget = (limits: BudgetLimits, locale: Locale) =>
  apiFetch<BudgetStatus>(BUDGET_PATHS.budget, { method: "PUT", body: JSON.stringify(limits), locale });

const raiseBody = (dailyUsd: number) => {
  const body: BudgetRaise = { dailyUsd };
  return JSON.stringify(body);
};

/** Core refuses a raise that is not above the cap in force (`VALIDATION_FAILED` on `dailyUsd`). */
export const raiseToday = (dailyUsd: number, locale: Locale) =>
  apiFetch<BudgetStatus>(BUDGET_PATHS.raiseToday, { method: "POST", body: raiseBody(dailyUsd), locale });

/** A cap that is `null` is cleared: "no org cap", never a zero budget. Both keys are always sent. */
export const updateOrgBudget = (orgId: string, limits: OrgBudgetLimits, locale: Locale) =>
  apiFetch<OrgBudgetStatus>(ORG_BUDGET_PATHS.budget(orgId), {
    method: "PUT",
    body: JSON.stringify(limits),
    locale,
  });

/** The org's own daily cap for today; the platform cap still applies on top. */
export const raiseOrgToday = (orgId: string, dailyUsd: number, locale: Locale) =>
  apiFetch<OrgBudgetStatus>(ORG_BUDGET_PATHS.raiseToday(orgId), {
    method: "POST",
    body: raiseBody(dailyUsd),
    locale,
  });
