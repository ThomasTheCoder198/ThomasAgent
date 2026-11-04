import { afterEach, describe, expect, it, vi } from "vitest";

import { listVisitorConversations, listVisitors } from "./api";

function core(data: unknown, cursor: string | null) {
  const fetchMock = vi.fn(
    async (_input: RequestInfo | URL) =>
      new Response(JSON.stringify({ data, meta: { requestId: "r", page: { cursor, limit: 100 } } }), {
        status: 200,
      }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

afterEach(() => vi.unstubAllGlobals());

describe("widget visitor lists", () => {
  it("reads core's {data, meta.page} envelope into the page the hooks use", async () => {
    const fetchMock = core([{ id: "vis_1" }], "next-1");
    await expect(listVisitors("org", "agent", "en", "cur-0")).resolves.toEqual({
      items: [{ id: "vis_1" }],
      nextCursor: "next-1",
    });
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain("/widget/visitors?cursor=cur-0");
  });

  it("returns a visitor's conversations as items", async () => {
    core([{ id: "c1" }], null);
    await expect(listVisitorConversations("org", "agent", "vis_1", "en")).resolves.toEqual({
      items: [{ id: "c1" }],
    });
  });
});
