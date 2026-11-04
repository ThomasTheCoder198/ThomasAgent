// @vitest-environment node
import { randomBytes } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { buildWidget, checkArtifacts, DIST_DIR, gzipBytes } from "../build.mjs";

const small = Buffer.from("console.log('widget');");
const noise = () => randomBytes(40_000);

describe("build gates", () => {
  it("accepts small assets and reports the sum of separately gzipped frame assets", () => {
    const result = checkArtifacts({ loader: small, frameJS: small, frameCSS: small });
    expect(result.loader).toBe(gzipBytes(small));
    expect(result.frame).toBe(gzipBytes(small) * 2);
  });

  it("rejects an oversized loader", () => {
    expect(() => checkArtifacts({ loader: noise(), frameJS: small, frameCSS: small })).toThrow(
      /loader.*2048/,
    );
  });

  it.each(["frameJS", "frameCSS"])("rejects an oversized %s", (asset) => {
    expect(() =>
      checkArtifacts({ loader: small, frameJS: small, frameCSS: small, [asset]: noise() }),
    ).toThrow(/frame.*25600/);
  });

  it.each(["eval('bad')", "eval ('bad')", "new Function('bad')", "new\nFunction ('bad')"])(
    "rejects dynamic code: %s",
    (code) => {
      expect(() =>
        checkArtifacts({ loader: small, frameJS: Buffer.from(code), frameCSS: small }),
      ).toThrow(/dynamic code/);
    },
  );

  it("checks Uint8Array output from esbuild for dynamic code", () => {
    const code = new TextEncoder().encode("eval('bad')");
    expect(() => checkArtifacts({ loader: code, frameJS: small, frameCSS: small })).toThrow(
      /dynamic code/,
    );
  });
});

it("emits real, budgeted assets with a stable manifest and preserves the embed placeholder", async () => {
  const first = await buildWidget();
  const second = await buildWidget();
  expect(second.manifest).toEqual(first.manifest);
  const manifest = JSON.parse(await readFile(resolve(DIST_DIR, "manifest.json"), "utf8"));
  expect(manifest.loader).toBe("loader.js");
  expect(manifest.frame.js).toMatch(/^frame\.[A-Z0-9]+\.js$/);
  expect(manifest.frame.css).toMatch(/^frame\.[A-Z0-9]+\.css$/);
  const [loader, frameJS, frameCSS] = await Promise.all(
    [manifest.loader, manifest.frame.js, manifest.frame.css].map((name) =>
      readFile(resolve(DIST_DIR, name)),
    ),
  );
  expect(checkArtifacts({ loader, frameJS, frameCSS })).toEqual(first.sizes);
  expect(frameJS.toString()).toContain("renderMarkdown");
  expect(await readdir(DIST_DIR)).toContain(".gitkeep");
});
