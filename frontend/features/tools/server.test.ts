import { beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError } from "@/lib/api/client";
const { fetch, result, page, notFound } = vi.hoisted(() => ({
  fetch: vi.fn(),
  result: vi.fn(),
  page: vi.fn(),
  notFound: vi.fn(() => {
    throw new Error("not-found");
  }),
}));
vi.mock("server-only", () => ({}));
vi.mock("next/navigation", () => ({ notFound }));
vi.mock("@/lib/api/server", () => ({ serverFetch: fetch, serverFetchResult: result, serverFetchPage: page }));
import { getAppPage } from "./server";
beforeEach(() => vi.resetAllMocks());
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
  it("isolates signing-key and call failures from the usable app detail", async () => {
    fetch.mockResolvedValue({ app: { id: "a1" }, tools: [] });
    result.mockResolvedValue({ ok: false, message: "keys unavailable" });
    page.mockRejectedValue(
      new ApiError("INTERNAL_ERROR", "calls unavailable", 503, undefined, "req_calls123"),
    );
    expect(await getAppPage("o1", "a1")).toMatchObject({
      ok: true,
      data: {
        detail: { app: { id: "a1" } },
        keys: { ok: false },
        history: { ok: false, requestId: "req_calls123" },
      },
    });
  });
});
