import { ErrorCode } from "@/lib/errors/codes.gen";

import { ApiError } from "./client";
import { fieldErrorsOf } from "./field-errors";

/** A save refused because another record has the name: the message belongs on the name field, not in a toast. */
export function isNameTaken(error: unknown): boolean {
  if (!(error instanceof ApiError) || error.code !== ErrorCode.CONFLICT) return false;
  return fieldErrorsOf(error).some((entry) => entry.field === "name");
}
