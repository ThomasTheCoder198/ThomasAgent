/// <reference lib="webworker" />
import { type PrecacheEntry, Serwist, type SerwistGlobalConfig } from "serwist";

import { offlineFallback, runtimeCaching } from "../features/pwa/caching";

declare global {
  interface WorkerGlobalScope extends SerwistGlobalConfig {
    __SW_MANIFEST: (PrecacheEntry | string)[] | undefined;
  }
}

declare const self: ServiceWorkerGlobalScope;

// skipWaiting + clientsClaim: a new deploy's worker takes over at once, so the next navigation runs on new assets and no
// tab stays pinned to an old precache. Pages are never cached, so taking over cannot replay stale HTML.
const serwist = new Serwist({
  precacheEntries: self.__SW_MANIFEST,
  skipWaiting: true,
  clientsClaim: true,
  navigationPreload: true,
  runtimeCaching: runtimeCaching(),
  fallbacks: { entries: [offlineFallback] },
});

serwist.addEventListeners();
