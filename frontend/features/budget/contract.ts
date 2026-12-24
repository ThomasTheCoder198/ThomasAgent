import { SETTINGS_ROUTE } from "@/features/settings/contract";

/** The budget routes of core (contracts/openapi/core.v1.yaml, M4.1). Platform routes: no org in the path (R11). */
export const BUDGET_PATHS = {
  budget: "/api/v1/budget",
  raiseToday: "/api/v1/budget/raise-today",
} as const;

/** The org budget routes (M6 6.2-5): behind RequireOrg, so the org in the path is the one core checks the caps of. */
const enc = encodeURIComponent;
export const ORG_BUDGET_PATHS = {
  budget: (orgId: string) => `/api/v1/orgs/${enc(orgId)}/budget`,
  raiseToday: (orgId: string) => `/api/v1/orgs/${enc(orgId)}/budget/raise-today`,
} as const;

/** The ledger's money scale (`numeric(14,6)`): the smallest positive cap core can store. */
export const BUDGET_MIN_USD = 0.000001;

/** Core wants a raise above the cap in force; a cent is the smallest step a person would type. */
export const RAISE_MIN_STEP_USD = 0.01;

/** What the raise dialog suggests above the cap in force. */
export const RAISE_SUGGESTED_STEP_USD = 1;

/** The org tab's row anchor (`/settings#org-budget`). */
export const ORG_BUDGET_SECTION_ID = "org-budget";

/** The Settings row's anchor: the run-cap notice links to it. */
export const BUDGET_SECTION_ID = "budget-guard";
export const BUDGET_SETTINGS_HREF = `${SETTINGS_ROUTE}#${BUDGET_SECTION_ID}`;
