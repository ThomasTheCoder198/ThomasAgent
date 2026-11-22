# pwa

## Purpose

Makes the web app installable (spec §10.1, M5 ruling R12): the web manifest identity and icons, the Serwist service
worker, its caching rules and the offline page. It deliberately caches nothing authenticated: no API response, no
signed-in page, no RSC payload, no chat stream.

## Entry points

- `brand.ts` — app name, short name, theme colours and icon paths; read by `app/manifest.ts` and `app/layout.tsx`
  (`metadata.appleWebApp`, `viewport.themeColor`).
- `registration.ts` — `SW_URL` (`/serwist/sw.js`), `OFFLINE_ROUTE` (`/offline`), `serviceWorkerEnabled(nodeEnv)`.
- `caching.ts` — `runtimeCaching()` and `offlineFallback`, imported by `app/sw.ts` (pure, unit-tested).
- `PwaProvider.tsx` — wraps the app in the root layout; registers the worker in production only.
- `OfflineNotice.tsx` — what `app/offline/page.tsx` renders.
- Outside this folder: `app/sw.ts` (the worker), `app/serwist/[path]/route.ts` (Serwist's Turbopack route handler that
  bundles `app/sw.ts` with esbuild at `next build` and serves `/serwist/sw.js`), `app/manifest.ts`, `app/icon.png`,
  `app/apple-icon.png`, `public/icons/*`, the `/serwist/:path*` headers in `next.config.ts`, and the `proxy.ts` matcher.

## Dependencies

- Uses: `serwist`, `@serwist/turbopack` (route, `withSerwist`, `SerwistProvider`), `esbuild` (dev dependency, build time),
  `features/shell/EmptyState`, `components/ui/Button`, messages namespace `offline`.
- Used by: `app/layout.tsx`, `app/manifest.ts`, `app/sw.ts`, `app/offline/page.tsx`.

## Run & test

```bash
npm test -- features/pwa app/manifest.test.ts proxy.test.ts next.config.test.ts
npm run build && node .next/standalone/server.js   # copy public/ and .next/static into .next/standalone first
```

The worker only registers in a production build; `next dev` never does (no stale caches while developing). Check it in
Chrome DevTools → Application (Manifest: no installability errors; Service workers: `/serwist/sw.js`, scope `/`).

## Conventions

- **Caching rules (R12).** Precache = hashed `.next/static` output (JS, CSS, images, next/font files) + `public/icons` +
  `/offline`. Runtime: `/_next/static/*` cache-first; same-origin page navigations network-only (so the offline fallback
  can catch them; never cached); everything else matches no rule, so the worker never calls `respondWith` and the browser
  fetches natively (`/api/*`, chat SSE, RSC payloads, presigned storage uploads). Serwist's `defaultCache` is not used: it
  caches pages, RSC and same-origin API responses.
- **Updates.** `skipWaiting` + `clientsClaim`: a new deploy's worker takes over at once, so the next navigation runs on
  the new assets. Safe because pages are never cached. `/serwist/sw.js` is served `Cache-Control: no-cache, no-store,
must-revalidate` with `Service-Worker-Allowed: /`.
- **No install button.** No custom `beforeinstallprompt` UI (Next guide: not cross-platform, not on iOS). iOS installs via
  Share → Add to Home Screen using `apple-icon.png` and `appleWebApp`.
- `cacheOnNavigation` and `reloadOnOnline` are off in `PwaProvider`: the first would cache every signed-in page, the
  second would reload the chat and drop a composer draft. The offline page retries by itself on `online`.
- `/offline` renders per request (the root layout reads the locale cookie), so it is fetched into the precache at
  install; its language is the one active when the worker installed.
- Icons are drawn from the `BrandMark` (violet `--primary` rounded square, radius 25% of its side) centred at 50% on the
  light theme colour, which keeps the mark inside the maskable safe circle.

## Common failures

- Install or offline page redirects to `/login` → the path is missing from the `proxy.ts` matcher exclusions → add it
  and a case to `proxy.test.ts`.
- `next build` fails with `EBUSY ... .next/standalone` on Windows → a process (often a shell started there) holds the
  folder → stop it and rebuild.
- `/serwist/sw.js` 404 → the route did not prerender (`generateStaticParams`) → check the build log for esbuild errors.
