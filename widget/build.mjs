import { build } from "esbuild";
import { mkdir, readdir, unlink, writeFile } from "node:fs/promises";
import { basename, dirname, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { gzipSync } from "node:zlib";

const PACKAGE_DIR = dirname(fileURLToPath(import.meta.url));
export const DIST_DIR = resolve(PACKAGE_DIR, "../backend-core/internal/widget/static/dist");
const KIB = 1024;
const GZIP_LEVEL = 9;
const BUDGET = { loader: 2 * KIB, frame: 25 * KIB };
const DYNAMIC_CODE = /\beval\s*\(|\bnew\s+Function\s*\(/;
const OWNED_OUTPUT = /^(loader\.js|frame\.[A-Z0-9]+\.(js|css)|manifest\.json)$/;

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

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  await buildWidget();
}
