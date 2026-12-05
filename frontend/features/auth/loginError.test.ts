import { describe, expect, it } from "vitest";

import { errorDefinitions } from "@/lib/errors/codes.gen";

import { loginErrorMessage } from "./loginError";

describe("loginErrorMessage", () => {
  it("maps a catalog code to its message in the language", () => {
    expect(loginErrorMessage("AUTH_NOT_INVITED", "vi")).toBe("Email này chưa được mời vào tổ chức nào.");
    expect(loginErrorMessage("AUTH_NOT_INVITED", "en")).toBe(
      "This email has not been invited to any organization.",
    );
  });

  it("falls back to the generic message for an unknown code and never echoes it", () => {
    const message = loginErrorMessage("<script>alert(1)</script>", "en");
    expect(message).toBe(errorDefinitions.INTERNAL_ERROR.message.en);
    expect(message).not.toContain("script");
  });

  it("does not treat object prototype keys as codes", () => {
    expect(loginErrorMessage("constructor", "en")).toBe(errorDefinitions.INTERNAL_ERROR.message.en);
  });

  it("shows nothing without an error", () => {
    expect(loginErrorMessage(undefined, "vi")).toBeUndefined();
    expect(loginErrorMessage("", "vi")).toBeUndefined();
  });
});
