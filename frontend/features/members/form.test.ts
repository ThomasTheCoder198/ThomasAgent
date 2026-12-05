import { describe, expect, it } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { problemsFromError, validateInvite } from "./form";

const failure = (code: ErrorCode, details?: Record<string, unknown>) => new ApiError(code, "x", 409, details);

describe("invite form", () => {
  it("requires an email in a valid format and at least one permission", () => {
    expect(validateInvite("", 1)).toEqual({ email: "required" });
    expect(validateInvite("   ", 1)).toEqual({ email: "required" });
    expect(validateInvite("not-an-email", 1)).toEqual({ email: "invalid" });
    expect(validateInvite("a@b.co", 0)).toEqual({ permissions: "required" });
    expect(validateInvite(" A@B.co ", 2)).toEqual({});
  });

  it("maps the member conflicts onto the email field", () => {
    expect(problemsFromError(failure(ErrorCode.MEMBER_ALREADY_EXISTS))).toEqual({ email: "taken" });
    expect(problemsFromError(failure(ErrorCode.MEMBER_IS_PLATFORM_ADMIN))).toEqual({ email: "admin" });
  });

  it("maps VALIDATION_FAILED field details, and leaves anything else for a toast", () => {
    const fields = [
      { field: "email", code: "INVALID" },
      { field: "permissions", code: "REQUIRED" },
    ];
    expect(problemsFromError(failure(ErrorCode.VALIDATION_FAILED, { fields }))).toEqual({
      email: "invalid",
      permissions: "required",
    });
    expect(problemsFromError(failure(ErrorCode.FORBIDDEN))).toEqual({});
    expect(problemsFromError(new Error("boom"))).toEqual({});
  });
});
