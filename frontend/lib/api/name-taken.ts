import { ErrorCode } from "@/lib/errors/codes.gen";

import { ApiError } from "./client";

/** A save refused because another record has the name: the message belongs on the name field, not in a toast. */
export function isNameTaken(error: unknown): boolean {
  if (!(error instanceof ApiError) || error.code !== ErrorCode.CONFLICT) return false;
  const fields = error.details?.fields as { field: string }[] | undefined;
  return !!fields?.some((entry) => entry.field === "name");
}
