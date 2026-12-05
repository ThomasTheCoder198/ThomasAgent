import { describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";

vi.mock("server-only", () => ({}));
const { redirect } = vi.hoisted(() => ({
  redirect: vi.fn(() => {
    throw new Error("NEXT_REDIRECT");
  }),
}));
vi.mock("next/navigation", () => ({ redirect }));
const { serverFetch } = vi.hoisted(() => ({ serverFetch: vi.fn() }));
vi.mock("@/lib/api/server", () => ({ serverFetch }));

const USER = { id: "u1", email: "m@example.com", displayName: "M" };

describe("getMe", () => {
  it("parses the kind and memberships of /auth/me", async () => {
    const me = { user: USER, kind: "member", memberships: [{ orgId: "o1", permissions: ["agents.read"] }] };
    serverFetch.mockResolvedValueOnce(me);
    const { getMe, requireUser } = await import("./session");
    await expect(getMe("/chat")).resolves.toEqual(me);
    serverFetch.mockResolvedValueOnce(me);
    await expect(requireUser("/chat")).resolves.toEqual(USER);
    expect(serverFetch).toHaveBeenCalledWith("/api/v1/auth/me");
  });

  it("redirects to login when core says unauthenticated", async () => {
    serverFetch.mockRejectedValueOnce(new ApiError("AUTH_SESSION_EXPIRED", "expired", 401));
    const { requireUser } = await import("./session");
    await expect(requireUser("/chat")).rejects.toThrow("NEXT_REDIRECT");
    expect(redirect).toHaveBeenCalledWith("/login?next=%2Fchat");
  });

  it("rethrows other failures", async () => {
    serverFetch.mockRejectedValueOnce(new ApiError("INTERNAL_ERROR", "x", 500));
    const { getMe } = await import("./session");
    await expect(getMe()).rejects.toThrow("x");
  });
});
