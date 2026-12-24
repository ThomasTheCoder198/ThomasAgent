import { describe, expect, it } from "vitest";

import { AUTH_PATHS, HOME_ROUTE, isPublicAuthPath, safeNext } from "./paths";

describe("isPublicAuthPath", () => {
  it.each([
    AUTH_PATHS.login,
    AUTH_PATHS.providers,
    AUTH_PATHS.googleStart,
    AUTH_PATHS.googleCallback,
    "/api/v1/auth/google/anything",
  ])("treats %s as public", (path) => {
    expect(isPublicAuthPath(path)).toBe(true);
  });

  it.each([AUTH_PATHS.me, AUTH_PATHS.logout, "/api/v1/auth/googleish", "/api/v1/orgs"])(
    "keeps %s behind the session",
    (path) => {
      expect(isPublicAuthPath(path)).toBe(false);
    },
  );
});

describe("safeNext", () => {
  // Browsers read a backslash as a slash and drop tabs and newlines, so each of these can name another host.
  it.each([
    "/\\evil.com",
    "/\\/evil.com",
    "/\t/evil.com",
    "/\n/evil.com",
    "/\r/evil.com",
    "//evil.com",
    "//",
    "/.//evil.com",
    "/x/..//evil.com",
    "https://evil.com/chat",
    "javascript:alert(1)",
    "chat",
    "",
  ])("sends %j home", (next) => {
    expect(safeNext(next)).toBe(HOME_ROUTE);
  });

  it("sends a missing target home", () => {
    expect(safeNext(undefined)).toBe(HOME_ROUTE);
  });

  it.each(["/chat", "/agents/a1?tab=tools#models", "/usage?org=o1&range=7d"])("keeps %s", (next) => {
    expect(safeNext(next)).toBe(next);
  });
});
