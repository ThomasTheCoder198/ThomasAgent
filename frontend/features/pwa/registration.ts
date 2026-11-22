/**
 * Where the service worker lives and when it runs. Kept free of Serwist imports so the route handler and the root
 * layout can read it without bundling the worker runtime.
 */

/** Served by the Serwist Turbopack route handler (`app/serwist/[path]/route.ts`); `Service-Worker-Allowed: /` widens its scope to the app. */
export const SW_URL = "/serwist/sw.js";

/** The page a navigation falls back to when the network is gone; public and precached at install. */
export const OFFLINE_ROUTE = "/offline";

/** Only a production build registers the worker: `next dev` must never leave stale caches behind. */
export function serviceWorkerEnabled(nodeEnv: string | undefined): boolean {
  return nodeEnv === "production";
}
