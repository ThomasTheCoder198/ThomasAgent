import { describe, expect, it } from "vitest";

import { AUTH_PATHS, isPublicAuthPath } from "./paths";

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
