import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
const { fetch, all, result, page, notFound } = vi.hoisted(() => ({
  fetch: vi.fn(),
  all: vi.fn(),
  result: vi.fn(),
  page: vi.fn(),
  notFound: vi.fn(() => {
    throw new Error("not-found");
  }),
}));
vi.mock("server-only", () => ({}));
vi.mock("next/navigation", () => ({ notFound }));
vi.mock("@/lib/api/server", () => ({
  serverFetch: fetch,
  serverFetchAll: all,
  serverFetchResult: result,
  serverFetchPage: page,
}));
import { ADMIN_ACCESS } from "@/lib/permissions/access";
import { getAppPage } from "./server";
beforeEach(() => {
  vi.resetAllMocks();
  all.mockResolvedValue([]);
});
describe("App detail loading", () => {
  it("renders notFound only for APP_NOT_FOUND with 404", async () => {
    fetch.mockRejectedValue(new ApiError("APP_NOT_FOUND", "missing", 404));
    await expect(getAppPage("o1", "a1", ADMIN_ACCESS)).rejects.toThrow("not-found");
    expect(notFound).toHaveBeenCalledOnce();
  });
  it("keeps a service failure recoverable with requestId", async () => {
    fetch.mockRejectedValue(new ApiError("INTERNAL_ERROR", "unavailable", 503, undefined, "req_12345678"));
    expect(await getAppPage("o1", "a1", ADMIN_ACCESS)).toEqual({
      ok: false,
      message: "unavailable",
      requestId: "req_12345678",
    });
    expect(notFound).not.toHaveBeenCalled();
  });
  it("isolates a signing-key failure from the usable app detail and does not fetch tools or versions", async () => {
    fetch.mockResolvedValue({ app: { id: "a1" } });
    result.mockResolvedValue({ ok: false, message: "keys unavailable" });
    expect(await getAppPage("o1", "a1", ADMIN_ACCESS)).toMatchObject({
      ok: true,
      data: {
        detail: { app: { id: "a1" } },
        keys: { ok: false },
      },
    });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(all).not.toHaveBeenCalled();
  });
  it("does not ask for the platform signing keys when the caller is a member", async () => {
    fetch.mockResolvedValue({ app: { id: "a1" } });
    const member = { isPlatformAdmin: false, permissions: ["tools.read"] };
    expect(await getAppPage("o1", "a1", member)).toMatchObject({ ok: true, data: { keys: null } });
    expect(result).not.toHaveBeenCalled();
  });
});
