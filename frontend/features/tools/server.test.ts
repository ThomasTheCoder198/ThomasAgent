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
import { getAppPage } from "./server";
beforeEach(() => {
  vi.resetAllMocks();
  all.mockResolvedValue([]);
});
describe("App detail loading", () => {
  it("renders notFound only for APP_NOT_FOUND with 404", async () => {
    fetch.mockRejectedValue(new ApiError("APP_NOT_FOUND", "missing", 404));
    await expect(getAppPage("o1", "a1")).rejects.toThrow("not-found");
    expect(notFound).toHaveBeenCalledOnce();
  });
  it("keeps a service failure recoverable with requestId", async () => {
    fetch.mockRejectedValue(new ApiError("INTERNAL_ERROR", "unavailable", 503, undefined, "req_12345678"));
    expect(await getAppPage("o1", "a1")).toEqual({
      ok: false,
      message: "unavailable",
      requestId: "req_12345678",
    });
    expect(notFound).not.toHaveBeenCalled();
  });
  it("isolates a signing-key failure from the usable app detail and does not fetch tools or versions", async () => {
    fetch.mockResolvedValue({ app: { id: "a1" } });
    result.mockResolvedValue({ ok: false, message: "keys unavailable" });
    expect(await getAppPage("o1", "a1")).toMatchObject({
      ok: true,
      data: {
        detail: { app: { id: "a1" } },
        keys: { ok: false },
      },
    });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(all).not.toHaveBeenCalled();
  });
});
