import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { EMAIL_PATTERN, normalizeEmail } from "./contract";

export type EmailProblem = "required" | "invalid" | "taken" | "admin";
export type PermissionsProblem = "required";
export type InviteProblems = { email?: EmailProblem; permissions?: PermissionsProblem };

/**
 * Checks a person can fix before asking core (frontend rule 10). A member with no permission can do nothing, so at
 * least one is required here even though core accepts an empty list; core stays the authority.
 */
export function validateInvite(email: string, permissionCount: number): InviteProblems {
  const problems: InviteProblems = {};
  const value = normalizeEmail(email);
  if (value === "") problems.email = "required";
  else if (!EMAIL_PATTERN.test(value)) problems.email = "invalid";
  if (permissionCount === 0) problems.permissions = "required";
  return problems;
}

type WireField = { field: string; code: string };

/**
 * What a failed invite says about the form's fields: a duplicate or the admin's email belongs to the email field
 * (not a toast), and `VALIDATION_FAILED` names its fields. Anything else is empty, so the caller toasts it.
 */
export function problemsFromError(error: unknown): InviteProblems {
  if (!(error instanceof ApiError)) return {};
  if (error.code === ErrorCode.MEMBER_ALREADY_EXISTS) return { email: "taken" };
  if (error.code === ErrorCode.MEMBER_IS_PLATFORM_ADMIN) return { email: "admin" };
  return error.code === ErrorCode.VALIDATION_FAILED ? problemsFromFields(error) : {};
}

function problemsFromFields(error: ApiError): InviteProblems {
  const problems: InviteProblems = {};
  for (const { field, code } of (error.details?.fields as WireField[] | undefined) ?? []) {
    if (field === "email") problems.email = code === "REQUIRED" ? "required" : "invalid";
    if (field === "permissions") problems.permissions = "required";
  }
  return problems;
}
