// Types only: the bundler erases these imports, so the frontend build never reaches into widget/.
import type * as Bundle from "../../../../widget/src/preview/entry";

export type PreviewBundle = typeof Bundle;

const MANIFEST_URL = "/widget-preview/manifest.json";
const BUNDLE_DIR = "/widget-preview/";

/** The generated bundle is absent: nobody ran `task widget:build` (dev) or the image build skipped it. */
export class PreviewBundleMissing extends Error {
  constructor() {
    super("widget preview bundle missing: run `task widget:build`");
  }
}

type Importer = (url: string) => Promise<PreviewBundle>;
// `webpackIgnore`/`turbopackIgnore`: the file is generated into public/ and fetched by the browser, never bundled.
const browserImport: Importer = (url) => import(/* webpackIgnore: true */ /* turbopackIgnore: true */ url);

let cached: Promise<PreviewBundle> | undefined;

/** Loads the widget's preview module through its manifest (the file name carries a content hash). */
export function loadPreviewBundle(importer: Importer = browserImport): Promise<PreviewBundle> {
  const load = async () => {
    let js: unknown;
    try {
      const response = await fetch(MANIFEST_URL, { cache: "no-store" });
      if (!response.ok) throw new PreviewBundleMissing();
      js = ((await response.json()) as { js?: unknown }).js;
    } catch {
      throw new PreviewBundleMissing();
    }
    if (typeof js !== "string" || !/^preview\.[A-Za-z0-9]+\.js$/.test(js)) throw new PreviewBundleMissing();
    return importer(`${BUNDLE_DIR}${js}`);
  };
  if (importer !== browserImport) return load();
  cached ??= load();
  cached.catch(() => (cached = undefined));
  return cached;
}
