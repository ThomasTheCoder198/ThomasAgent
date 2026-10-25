import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

/** Core's VALIDATION_FAILED details.fields identifies the field and catalog field code. */
function budgetField(item: unknown): "daily" | "run" | undefined {
  if (
    !item ||
    typeof item !== "object" ||
    !("field" in item) ||
    !("code" in item) ||
    item.code !== "INVALID"
  ) {
    return undefined;
  }
  if (item.field === "dailyUsd") return "daily";
  return item.field === "runUsd" ? "run" : undefined;
}

export function rejectedBudgetFields(error: unknown): Set<"daily" | "run"> {
  if (!(error instanceof ApiError) || error.code !== ErrorCode.VALIDATION_FAILED) return new Set();
  const fields = error.details?.fields;
  if (!Array.isArray(fields)) return new Set();
  const rejected = new Set<"daily" | "run">();
  for (const item of fields) {
    const field = budgetField(item);
    if (field) rejected.add(field);
  }
  return rejected;
}
