import { afterEach, describe, expect, it, vi } from "vitest";

import { clearPreviewCache, loadPreview } from "./preview";

const preview = { fileId: "f1", version: 2, provider: "local", pageCount: 3, blocks: [] };

afterEach(() => {
  vi.unstubAllGlobals();
  clearPreviewCache();
});

describe("loadPreview", () => {
  it("reads the preview through core's app proxy once per file version", async () => {
    const fetchMock = vi.fn<typeof fetch>(async () => new Response(JSON.stringify(preview), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await loadPreview("o1", "k1", "f1", 2, "vi");
    await loadPreview("o1", "k1", "f1", 2, "vi");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases/k1/files/f1/preview",
    );
  });

  it("refetches for a newer version even when the positional block ids are unchanged (Codex round 2 #4)", async () => {
    const block = (text: string) => ({
      blockId: "p1-b1",
      nodeId: "n",
      type: "text",
      text,
      locator: { kind: "text_lines" },
    });
    const v2 = { ...preview, blocks: [block("Hoàn tiền trong 7 ngày.")] };
    const v3 = { ...preview, version: 3, blocks: [block("Hoàn tiền trong 14 ngày.")] };
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response(JSON.stringify(v2), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(v3), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(loadPreview("o1", "k1", "f1", 2, "vi")).resolves.toEqual(v2);
    await expect(loadPreview("o1", "k1", "f1", 3, "vi")).resolves.toEqual(v3);
    await expect(loadPreview("o1", "k1", "f1", 3, "vi")).resolves.toEqual(v3);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("does not cache a failure", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: { code: "RAGX_UNAVAILABLE", message: "x" } }), { status: 503 }),
      )
      .mockResolvedValueOnce(new Response(JSON.stringify(preview), { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    await expect(loadPreview("o1", "k1", "f1", 2, "vi")).rejects.toBeDefined();
    await expect(loadPreview("o1", "k1", "f1", 2, "vi")).resolves.toEqual(preview);
  });
});
