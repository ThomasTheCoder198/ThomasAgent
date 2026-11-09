import type { ErrorCode as Catalog } from "../../../../frontend/lib/errors/codes.gen";

// The generated catalog is ~19 KB raw and an object literal cannot be tree-shaken, so the frame
// bundles only the codes it handles. `satisfies` keeps each value tied to the generated catalog:
// a renamed or removed code fails the type check instead of drifting silently.
export const ErrorCode = {
  CONVERSATION_NOT_FOUND: "CONVERSATION_NOT_FOUND",
  INTERNAL_ERROR: "INTERNAL_ERROR",
  RATE_LIMITED: "RATE_LIMITED",
  VISITOR_IDENTITY_REQUIRED: "VISITOR_IDENTITY_REQUIRED",
  VISITOR_RUN_IN_PROGRESS: "VISITOR_RUN_IN_PROGRESS",
  VISITOR_TOKEN_INVALID: "VISITOR_TOKEN_INVALID",
  WIDGET_BUDGET_EXCEEDED: "WIDGET_BUDGET_EXCEEDED",
  WIDGET_NOT_FOUND: "WIDGET_NOT_FOUND",
} as const satisfies Partial<typeof Catalog>;
