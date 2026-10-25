import "server-only";

import { serverFetchResult, type Loaded } from "@/lib/api/server";
import type { BudgetStatus } from "@/lib/core/types";

import { BUDGET_PATHS } from "./contract";

/** Settings loads the status with its other data; a failure shows in the Budget guard row, not as empty fields. */
export const getBudgetStatus = (): Promise<Loaded<BudgetStatus>> =>
  serverFetchResult<BudgetStatus>(BUDGET_PATHS.budget);
