import {
  CacheFirst,
  ExpirationPlugin,
  NetworkOnly,
  type RouteMatchCallbackOptions,
  type RuntimeCaching,
} from "serwist";

import { OFFLINE_ROUTE } from "./registration";

export { OFFLINE_ROUTE };

export const STATIC_CACHE_NAME = "next-static";
const STATIC_PREFIX = "/_next/static/";
const API_PREFIX = "/api/";
/** Hashed build files never change under one URL; the cap only bounds what old deploys leave behind. */
const STATIC_MAX_ENTRIES = 256;
const SECONDS_PER_DAY = 86_400;
const STATIC_MAX_AGE_DAYS = 30;

type MatchInput = Pick<RouteMatchCallbackOptions, "url" | "request" | "sameOrigin">;

const isDocument = (request: Request) => request.mode === "navigate" || request.destination === "document";

/**
 * Two rules only (ruling R12). Built static assets are cache-first. Page navigations go to the network with no cache,
 * so the offline fallback can catch a failure, and a signed-in page is never replayed from a cache. Everything else
 * (`/api/*`, the chat SSE stream, RSC payloads, presigned storage uploads) matches no rule, so the worker never calls
 * `respondWith` for it and the browser fetches it natively: nothing authenticated is cached and long streams never
 * pass through the worker. Serwist's `defaultCache` is deliberately not used: it caches pages, RSC and same-origin
 * API responses.
 */
export function runtimeCaching(): RuntimeCaching[] {
  return [
    {
      matcher: ({ url, sameOrigin }: MatchInput) => sameOrigin && url.pathname.startsWith(STATIC_PREFIX),
      handler: new CacheFirst({
        cacheName: STATIC_CACHE_NAME,
        plugins: [
          new ExpirationPlugin({
            maxEntries: STATIC_MAX_ENTRIES,
            maxAgeSeconds: STATIC_MAX_AGE_DAYS * SECONDS_PER_DAY,
          }),
        ],
      }),
    },
    {
      matcher: ({ url, request, sameOrigin }: MatchInput) =>
        sameOrigin && isDocument(request) && !url.pathname.startsWith(API_PREFIX),
      handler: new NetworkOnly(),
    },
  ];
}

/** A document that fails on the network shows the precached offline page instead of the browser's error. */
export const offlineFallback = {
  url: OFFLINE_ROUTE,
  matcher: ({ request }: { request: Request }) => isDocument(request),
};
