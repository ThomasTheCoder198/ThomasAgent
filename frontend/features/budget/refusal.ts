import type { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

/** Whose daily cap refused the send: the platform's, or the org's own (M6 6.2-5). */
export type BudgetScope = "platform" | "org";

/**
 * `details` of `BUDGET_DAILY_EXCEEDED`: what was spent against which cap, and when the day turns over (D1). For
 * scope `org`, `spentUsd` is the org's own spend and `limitUsd` its own cap.
 */
export type BudgetRefusal = { scope: BudgetScope } & (
  | { amountsHidden?: false; spentUsd: number; limitUsd: number; resetsAt: string }
  /** A member without `usage.read` gets the scope only (D12): no amounts, no way to raise the cap. */
  | { amountsHidden: true }
);

const isNonnegativeFinite = (value: unknown): value is number =>
  typeof value === "number" && Number.isFinite(value) && value >= 0;

const isTimestamp = (value: unknown): value is string =>
  typeof value === "string" && Number.isFinite(Date.parse(value));

/** Core before 6.2-5 sends no scope: that refusal was always the platform's. Any other value is not a scope. */
const scopeOf = (value: unknown): BudgetScope | undefined => {
  if (value === undefined || value === "platform") return "platform";
  return value === "org" ? "org" : undefined;
};

/** Core keeps only `scope` for a member without `usage.read` (D12). */
const hasNoAmounts = (details: Record<string, unknown> | undefined) =>
  ["spentUsd", "limitUsd", "resetsAt"].every((key) => details?.[key] === undefined);

/** Reads the refusal off a failed send; anything else, or details that do not parse, is not a budget refusal. */
export function budgetRefusalOf(error: ApiError | undefined): BudgetRefusal | undefined {
  if (error?.code !== ErrorCode.BUDGET_DAILY_EXCEEDED) return undefined;
  const { spentUsd, limitUsd, resetsAt, scope } = error.details ?? {};
  const known = scopeOf(scope);
  if (known && hasNoAmounts(error.details)) return { scope: known, amountsHidden: true };
  if (!isNonnegativeFinite(spentUsd) || !isNonnegativeFinite(limitUsd) || !isTimestamp(resetsAt) || !known) {
    return undefined;
  }
  return { spentUsd, limitUsd, resetsAt, scope: known };
}
