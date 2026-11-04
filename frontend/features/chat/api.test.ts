import { afterEach, describe, expect, it, vi } from "vitest";

import { ErrorCode } from "@/lib/errors/codes.gen";

import { fetchConversation, steerRun, stopRun } from "./api";

afterEach(() => vi.unstubAllGlobals());

describe("steerRun", () => {
  it("posts the text to the run under the org", async () => {
    const fetchMock = vi.fn(
      async () => new Response(JSON.stringify({ data: { queued: true }, meta: {} }), { status: 202 }),
    );
    vi.stubGlobal("fetch", fetchMock);
    await steerRun("o1", "r1", "Chỉ cần bảng giá", "vi");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/orgs/o1/runs/r1/steer");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({ text: "Chỉ cần bảng giá" });
  });

  it("surfaces RUN_NOT_ACTIVE as a catalog error", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: { code: "RUN_NOT_ACTIVE", message: "x" } }), { status: 409 }),
      ),
    );
    await expect(steerRun("o1", "r1", "x", "vi")).rejects.toMatchObject({ code: ErrorCode.RUN_NOT_ACTIVE });
  });
});

describe("stopRun", () => {
  it("posts to the run's stop endpoint and returns what core says", async () => {
    const fetchMock = vi.fn(
      async () =>
        new Response(JSON.stringify({ data: { runId: "r1", status: "cancelled" }, meta: {} }), {
          status: 202,
        }),
    );
    vi.stubGlobal("fetch", fetchMock);
    await expect(stopRun("o1", "r1", "vi")).resolves.toEqual({ runId: "r1", status: "cancelled" });
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/orgs/o1/runs/r1/stop");
    expect(init.method).toBe("POST");
  });

  it("surfaces an unknown run as NOT_FOUND", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: "x" } }), { status: 404 }),
      ),
    );
    await expect(stopRun("o1", "nope", "vi")).rejects.toMatchObject({ code: ErrorCode.NOT_FOUND });
  });
});

describe("fetchConversation", () => {
  it("reads the stored conversation with its last run", async () => {
    const detail = { id: "c1", messages: [], lastRun: { id: "r1", status: "running", errorCode: "" } };
    const fetchMock = vi.fn(
      async (url: string) =>
        new Response(JSON.stringify({ data: url.includes("/messages") ? [] : detail, meta: {} })),
    );
    vi.stubGlobal("fetch", fetchMock);
    await expect(fetchConversation("o1", "c1", "vi")).resolves.toEqual(detail);
    expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe("/api/v1/orgs/o1/conversations/c1");
  });
});
