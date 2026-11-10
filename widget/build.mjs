import { build } from "esbuild";
import { mkdir, readdir, unlink, writeFile } from "node:fs/promises";
import { basename, dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { gzipSync } from "node:zlib";

const PACKAGE_DIR = dirname(fileURLToPath(import.meta.url));
export const DIST_DIR = resolve(PACKAGE_DIR, "../backend-core/internal/widget/static/dist");
// The operator console loads this bundle at runtime; it is generated, never committed (see frontend/README.md).
export const PREVIEW_DIR = resolve(PACKAGE_DIR, "../frontend/public/widget-preview");
const OWNED_PREVIEW_OUTPUT = /^(preview\.[A-Z0-9]+\.js|manifest\.json)$/;
const KIB = 1024;
const GZIP_LEVEL = 9;
const BUDGET = { loader: 2 * KIB, frame: 25 * KIB };
const DYNAMIC_CODE = /\beval\s*\(|\bnew\s+Function\s*\(/;
const OWNED_OUTPUT = /^(loader\.js|frame\.[A-Z0-9]+\.(js|css)|manifest\.json)$/;

// The frame escapes raw HTML and has no use for images or reference definitions, so micromark's
// html, image and definition constructs are dead weight (about 2 KB gzip). markdown.ts disables the
// same constructs at runtime, so behaviour is identical with or without this build-only trim.
const TRIMMED_CONSTRUCTS = `
import { attention, autolink, blockQuote, characterEscape, characterReference, codeFenced, codeIndented, codeText, hardBreakEscape, headingAtx, labelEnd, labelStartLink, lineEnding, list, setextUnderline, thematicBreak } from 'micromark-core-commonmark';
import { resolver as resolveText } from './initialize/text.js';
export const document = { 42: list, 43: list, 45: list, 48: list, 49: list, 50: list, 51: list, 52: list, 53: list, 54: list, 55: list, 56: list, 57: list, 62: blockQuote };
export const contentInitial = {};
export const flowInitial = { [-2]: codeIndented, [-1]: codeIndented, 32: codeIndented };
export const flow = { 35: headingAtx, 42: thematicBreak, 45: [setextUnderline, thematicBreak], 61: setextUnderline, 95: thematicBreak, 96: codeFenced, 126: codeFenced };
export const string = { 38: characterReference, 92: characterEscape };
export const text = { [-5]: lineEnding, [-4]: lineEnding, [-3]: lineEnding, 38: characterReference, 42: attention, 60: autolink, 91: labelStartLink, 92: [hardBreakEscape, characterEscape], 93: labelEnd, 95: attention, 96: codeText };
export const insideSpan = { null: [attention, resolveText] };
export const attentionMarkers = { null: [42, 95] };
export const disable = { null: [] };
`;
const trimMicromark = {
  name: "trim-micromark-constructs",
  setup(b) {
    b.onResolve({ filter: /^\.\/constructs\.js$/ }, (args) =>
      /micromark[\\/]lib$/.test(args.resolveDir)
        ? { path: "constructs", namespace: "trimmed", pluginData: args.resolveDir }
        : undefined,
    );
    b.onLoad({ filter: /.*/, namespace: "trimmed" }, (args) => ({
      contents: TRIMMED_CONSTRUCTS,
      resolveDir: args.pluginData,
    }));
  },
};

export function gzipBytes(content) {
  return gzipSync(content, { level: GZIP_LEVEL }).length;
}

export function checkArtifacts(artifacts) {
  for (const [name, content] of Object.entries(artifacts)) {
    if (DYNAMIC_CODE.test(Buffer.from(content).toString("utf8")))
      throw new Error(`${name}: dynamic code is forbidden`);
  }
  const sizes = {
    loader: gzipBytes(artifacts.loader),
    frameJS: gzipBytes(artifacts.frameJS),
    frameCSS: gzipBytes(artifacts.frameCSS),
  };
  sizes.frame = sizes.frameJS + sizes.frameCSS;
  for (const name of ["loader", "frame"]) {
    if (sizes[name] > BUDGET[name]) {
      throw new Error(`${name}: ${sizes[name]} gzip bytes exceeds ${BUDGET[name]} byte budget`);
    }
  }
  return sizes;
}

export async function buildWidget() {
  const common = {
    absWorkingDir: PACKAGE_DIR,
    bundle: true,
    minify: true,
    target: "es2020",
    platform: "browser",
    write: false,
    legalComments: "eof",
    charset: "utf8",
  };
  const loader = await build({
    ...common,
    entryPoints: ["src/loader.ts"],
    format: "iife",
    outfile: resolve(DIST_DIR, "loader.js"),
  });
  const frame = await build({
    ...common,
    entryPoints: { frame: "src/frame/main.ts" },
    format: "esm",
    entryNames: "[name].[hash]",
    outdir: DIST_DIR,
    plugins: [trimMicromark],
  });
  const files = [...loader.outputFiles, ...frame.outputFiles];
  const loaderFile = loader.outputFiles[0];
  const frameJS = frame.outputFiles.find((file) => file.path.endsWith(".js"));
  const frameCSS = frame.outputFiles.find((file) => file.path.endsWith(".css"));
  if (!frameJS || !frameCSS) throw new Error("Frame build must emit both JS and CSS");
  const sizes = checkArtifacts({
    loader: loaderFile.contents,
    frameJS: frameJS.contents,
    frameCSS: frameCSS.contents,
  });
  // Validate before replacing outputs, and preserve the backend worker's placeholder files.
  await mkdir(DIST_DIR, { recursive: true });
  for (const name of await readdir(DIST_DIR)) {
    if (OWNED_OUTPUT.test(name)) await unlink(resolve(DIST_DIR, name));
  }
  for (const file of files) await writeFile(file.path, file.contents);
  const manifest = {
    loader: basename(loaderFile.path),
    frame: { js: basename(frameJS.path), css: basename(frameCSS.path) },
  };
  await writeFile(resolve(DIST_DIR, "manifest.json"), `${JSON.stringify(manifest, null, 2)}\n`);
  for (const file of files)
    console.log(
      `${basename(file.path)}: ${file.contents.length} bytes raw, ${gzipBytes(file.contents)} bytes gzip`,
    );
  console.log(
    `loader: ${sizes.loader}/${BUDGET.loader} bytes gzip; frame JS + CSS: ${sizes.frame}/${BUDGET.frame} bytes gzip`,
  );
  console.log(`Wrote ${files.length + 1} files into ${DIST_DIR}`);
  return { manifest, sizes };
}

/** The console's Widget preview: the same frame UI plus CSS as text, one ES module, no budget (visitors never load it). */
export async function buildPreview() {
  const result = await build({
    absWorkingDir: PACKAGE_DIR,
    bundle: true,
    minify: true,
    target: "es2020",
    platform: "browser",
    write: false,
    charset: "utf8",
    format: "esm",
    entryPoints: { preview: "src/preview/entry.ts" },
    entryNames: "[name].[hash]",
    outdir: PREVIEW_DIR,
    loader: { ".css": "text" },
    plugins: [trimMicromark],
  });
  const js = result.outputFiles.find((file) => file.path.endsWith(".js"));
  if (!js) throw new Error("Preview build must emit JS");
  await mkdir(PREVIEW_DIR, { recursive: true });
  for (const name of await readdir(PREVIEW_DIR)) {
    if (OWNED_PREVIEW_OUTPUT.test(name)) await unlink(resolve(PREVIEW_DIR, name));
  }
  await writeFile(js.path, js.contents);
  const manifest = { js: basename(js.path) };
  await writeFile(
    resolve(PREVIEW_DIR, "manifest.json"),
    `${JSON.stringify(manifest, null, 2)}
`,
  );
  console.log(
    `${manifest.js}: ${js.contents.length} bytes raw, ${gzipBytes(js.contents)} bytes gzip (no budget)`,
  );
  return manifest;
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  const previewOnly = process.argv.includes("--preview-only");
  if (!previewOnly) await buildWidget();
  await buildPreview();
}
