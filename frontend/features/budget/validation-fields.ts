import { ApiError } from "@/lib/api/client";
import { fieldErrorsOf, type FieldError } from "@/lib/api/field-errors";
import { ErrorCode } from "@/lib/errors/codes.gen";

/** Core's VALIDATION_FAILED details.fields identifies the field and catalog field code. */
function budgetField({ field, code }: FieldError): "daily" | "run" | undefined {
  if (code !== "INVALID") return undefined;
  if (field === "dailyUsd") return "daily";
  return field === "runUsd" ? "run" : undefined;
}

export function rejectedBudgetFields(error: unknown): Set<"daily" | "run"> {
  if (!(error instanceof ApiError) || error.code !== ErrorCode.VALIDATION_FAILED) return new Set();
  const rejected = new Set<"daily" | "run">();
  for (const item of fieldErrorsOf(error)) {
    const field = budgetField(item);
    if (field) rejected.add(field);
  }
  return rejected;
}
