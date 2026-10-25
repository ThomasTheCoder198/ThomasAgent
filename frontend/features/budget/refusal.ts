import type { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

/** `details` of `BUDGET_DAILY_EXCEEDED`: what was spent against which cap, and when the day turns over (D1). */
export type BudgetRefusal = { spentUsd: number; limitUsd: number; resetsAt: string };

const isNonnegativeFinite = (value: unknown): value is number =>
  typeof value === "number" && Number.isFinite(value) && value >= 0;

const isTimestamp = (value: unknown): value is string =>
  typeof value === "string" && Number.isFinite(Date.parse(value));

/** Reads the refusal off a failed send; anything else, or details that do not parse, is not a budget refusal. */
export function budgetRefusalOf(error: ApiError | undefined): BudgetRefusal | undefined {
  if (error?.code !== ErrorCode.BUDGET_DAILY_EXCEEDED) return undefined;
  const { spentUsd, limitUsd, resetsAt } = error.details ?? {};
  if (!isNonnegativeFinite(spentUsd) || !isNonnegativeFinite(limitUsd) || !isTimestamp(resetsAt)) {
    return undefined;
  }
  return { spentUsd, limitUsd, resetsAt };
}
