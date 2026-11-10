import { afterEach, describe, expect, it, vi } from "vitest";

import { loadPreviewBundle, PreviewBundleMissing, type PreviewBundle } from "./previewBundle";

afterEach(() => vi.unstubAllGlobals());
const fake = { mount: vi.fn() } as unknown as PreviewBundle;

describe("loadPreviewBundle", () => {
  it("imports the hashed file named by the manifest", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify({ js: "preview.AB12CD.js" }))),
    );
    const importer = vi.fn(async () => fake);
    expect(await loadPreviewBundle(importer)).toBe(fake);
    expect(importer).toHaveBeenCalledWith("/widget-preview/preview.AB12CD.js");
  });

  it("reports a missing bundle (404 manifest) so the UI can say how to build it", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("", { status: 404 })),
    );
    await expect(loadPreviewBundle(vi.fn())).rejects.toBeInstanceOf(PreviewBundleMissing);
  });

  it("refuses a manifest that does not name a preview file", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify({ js: "../evil.js" }))),
    );
    await expect(loadPreviewBundle(vi.fn())).rejects.toBeInstanceOf(PreviewBundleMissing);
  });
});
