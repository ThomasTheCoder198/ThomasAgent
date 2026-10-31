import "server-only";

import { serverFetchResult, type Loaded } from "@/lib/api/server";
import type { BudgetStatus, OrgBudgetStatus } from "@/lib/core/types";

import { BUDGET_PATHS, ORG_BUDGET_PATHS } from "./contract";

/** Settings loads the status with its other data; a failure shows in the Budget guard row, not as empty fields. */
export const getBudgetStatus = (): Promise<Loaded<BudgetStatus>> =>
  serverFetchResult<BudgetStatus>(BUDGET_PATHS.budget);

/** The org tab's budget row: the org's own caps and spend, a failure shown in the row like the platform's. */
export const getOrgBudgetStatus = (orgId: string): Promise<Loaded<OrgBudgetStatus>> =>
  serverFetchResult<OrgBudgetStatus>(ORG_BUDGET_PATHS.budget(orgId));
