import { createSerwistRoute } from "@serwist/turbopack";

import { OFFLINE_ROUTE } from "@/features/pwa/registration";

// One revision per build: the offline page renders per request (locale cookie), so it is fetched into the precache at
// install rather than globbed from the build output.
const revision = crypto.randomUUID();

/**
 * Precache only what the offline page and the app shell need: hashed build output (including next/font files, which
 * Serwist's default pattern leaves out) and the install icons. The default `public/**` would also pull in the widget
 * preview bundle and docs that the installed app never uses offline.
 */
const PRECACHE_GLOBS = [".next/static/**/*.{js,css,ico,png,svg,webp,woff,woff2}", "public/icons/*.png"];

/** Builds `app/sw.ts` with esbuild at `next build` and serves it as `/serwist/sw.js` (Serwist's Turbopack route). */
export const { dynamic, dynamicParams, revalidate, generateStaticParams, GET } = createSerwistRoute({
  additionalPrecacheEntries: [{ url: OFFLINE_ROUTE, revision }],
  globPatterns: PRECACHE_GLOBS,
  swSrc: "app/sw.ts",
  useNativeEsbuild: true,
});
