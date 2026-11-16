import { beforeEach, describe, expect, it, vi } from "vitest";

import { CURRENT_ORG_COOKIE, CURRENT_ORG_COOKIE_OPTIONS, type Organization } from "./contract";

const mocks = vi.hoisted(() => ({
  set: vi.fn(),
  redirect: vi.fn((to: string): never => {
    throw new Error(`REDIRECT ${to}`);
  }),
  fetchOrg: vi.fn(),
}));
vi.mock("next/headers", () => ({ cookies: async () => ({ set: mocks.set }) }));
vi.mock("next/navigation", () => ({ redirect: mocks.redirect }));
vi.mock("@/lib/api/server", () => ({ serverFetchResult: mocks.fetchOrg }));

import { switchOrg } from "./actions";

const org = (over: Partial<Organization> = {}) =>
  ({ id: "o 1", deletedAt: null, ragxStatus: "ready", ...over }) as Organization;

describe("switchOrg", () => {
  beforeEach(() => {
    mocks.set.mockClear();
    mocks.redirect.mockClear();
  });

  it("remembers the org and opens a new chat", async () => {
    mocks.fetchOrg.mockResolvedValue({ ok: true, data: org() });
    await expect(switchOrg("o 1", "chat")).rejects.toThrow("REDIRECT /chat");
    expect(mocks.set).toHaveBeenCalledWith(CURRENT_ORG_COOKIE, "o 1", CURRENT_ORG_COOKIE_OPTIONS);
  });

  it("lands on the org's Knowledge Bases when asked to", async () => {
    mocks.fetchOrg.mockResolvedValue({ ok: true, data: org() });
    await expect(switchOrg("o 1", "knowledge-bases")).rejects.toThrow("REDIRECT /orgs/o%201/knowledge-bases");
  });

  it("falls back to a new chat for a target outside the closed set", async () => {
    mocks.fetchOrg.mockResolvedValue({ ok: true, data: org() });
    await expect(switchOrg("o 1", "https://evil.example" as never)).rejects.toThrow("REDIRECT /chat");
  });

  it.each([
    ["missing", { ok: false, message: "nope", requestId: "r1" }, "r1"],
    ["soft-deleted", { ok: true, data: org({ deletedAt: "2026-11-01T00:00:00Z" }) }, undefined],
    ["deleting", { ok: true, data: org({ ragxStatus: "deleting" }) }, undefined],
  ])("refuses an org that is %s, without touching the cookie", async (_name, loaded, requestId) => {
    mocks.fetchOrg.mockResolvedValue(loaded);
    await expect(switchOrg("o 1", "chat")).resolves.toEqual({ ok: false, requestId });
    expect(mocks.set).not.toHaveBeenCalled();
    expect(mocks.redirect).not.toHaveBeenCalled();
  });
});
