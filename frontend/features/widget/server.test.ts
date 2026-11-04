import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({ toString: () => "" }),
  headers: async () => new Headers(),
}));

function core(status: number, body: unknown) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify(body), { status })),
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("getAgentWidget", () => {
  it("returns the widget", async () => {
    core(200, { data: { id: "w1" } });
    const { getAgentWidget } = await import("./server");
    await expect(getAgentWidget("o1", "a1")).resolves.toEqual({ ok: true, data: { id: "w1" } });
  });

  it("treats WIDGET_NOT_FOUND as 'no widget yet', not a failure", async () => {
    core(404, { error: { code: "WIDGET_NOT_FOUND", message: "x" } });
    const { getAgentWidget } = await import("./server");
    await expect(getAgentWidget("o1", "a1")).resolves.toEqual({ ok: true, data: null });
  });

  it("carries any other failure to the tab", async () => {
    core(500, { error: { code: "INTERNAL_ERROR", message: "down", requestId: "r1" } });
    const { getAgentWidget } = await import("./server");
    await expect(getAgentWidget("o1", "a1")).resolves.toEqual({
      ok: false,
      message: "down",
      requestId: "r1",
    });
  });
});
