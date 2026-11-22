# frontend

## Purpose

The ThomasAgent web app (Next.js 16 App Router, React 19, Tailwind v4) in the Editorial Trust system (`ifixai.ai-design.md`): owner
login, the sidebar shell, and the chat surface with its run line, citations and evidence panel. It owns
no business data; everything comes from Go core through the same-origin `/api/v1/*` rewrite.

## Entry points

- `app/login/page.tsx` — owner sign-in.
- `app/(workspace)/layout.tsx` — session check (`requireUser`), sidebar, recents.
- `app/(workspace)/chat/page.tsx`, `chat/[id]/page.tsx` — chat surface (`features/chat`).
- `app/(workspace)/agents`, `agents/[id]` — Agents list and tabbed Agent settings (`features/agents`).
- `app/(workspace)/orgs/[orgId]/knowledge-bases`, `.../[kbId]` — Knowledge Base list and documents with presigned upload (`features/knowledge-bases`); `app/(workspace)/knowledge-bases` redirects to the current org's list.
- `app/(workspace)/usage` — the Usage page: cost by UTC day, model and role, with the range and org filter in the URL (`features/usage`). `app/(workspace)/tools` and `tools/[appId]` manage Custom Apps (`features/tools`). Optional `WEB_CORE_PUBLIC_URL` supplies the public core origin for JWKS; its path is not covered by the frontend API rewrite.
- `app/(workspace)/template.tsx` — route-change fade; the sidebar rail state comes from the `thomas_sidebar` cookie.
- `proxy.ts` — redirects to `/login` without a `thomas_session` cookie; forwards the path as `x-pathname`. The installable-app files (`/manifest.webmanifest`, icons, `/serwist/sw.js`, `/offline`) stay public.
- `app/manifest.ts`, `app/sw.ts`, `app/serwist/[path]/route.ts`, `app/offline/page.tsx` — the installable PWA (`features/pwa`): manifest, Serwist service worker (production builds only; never caches `/api/*`, SSE or signed-in pages) and the offline page.
- `app/globals.css` — Editorial Trust tokens (shadcn names) for light (sandy page, cream cards, ink `--border` for containers, `--divider` for rows, `--field` for inputs, `--brand`/`--error-solid` for paint-only violet and red, `--link` for links) and dark, plus the type/measure/geometry scale (`text-caption`, `text-body`, `text-page-title`, `text-hero`, `max-w-copy`, `w-rail`, `--layer-*`), mapped into Tailwind with `@theme inline`; root font 16px so the 4pt grid is Tailwind step x 4px. Fonts (Inter, Newsreader, IBM Plex Mono, each with the `vietnamese` subset) load in `app/layout.tsx`, which also mounts the Sonner `Toaster`.

## Dependencies

- Uses: Go core (`WEB_CORE_URL`), `contracts/` (generated `lib/errors/codes.gen.ts`; registry shapes from `contracts/openapi/core.v1.yaml`).
- Used by: the owner in the browser / installed PWA.

## Run & test

```bash
npm install
bun run dev:mock    # fake core (mock-core/) on :8787 + next dev on :3000; sign in as owner@thomas.local / metro-wayfinding
bun run dev         # against real core: WEB_CORE_URL=http://localhost:8080 bun run dev
npm run lint && npm run typecheck && npm test && npm run build
CORE_AUTH_OWNER_EMAIL=… CORE_AUTH_OWNER_PASSWORD=… npm run e2e          # needs a running app + core (or fake core); mock suite: e2e/README.md
SCREENS=1 npx playwright test --grep @screens --project desktop        # review captures into ../.impeccable/review
```

The frontend runs on the host, not in compose. From the repo root, use `task web:dev`
or `task web:dev:mock`; `task lint:frontend` and `task test:frontend` also run from there.
Bun is only the script runner; install with npm and keep `package-lock.json` as the lockfile of record.

The Agent > Widget tab's bot preview loads a generated bundle, `public/widget-preview/` (gitignored), at runtime. Build it with
`task widget:preview` (`task web:dev` does it first; `task widget:build` also does). A production image build (the
`Dockerfile`, no compose service uses it today) must run `task widget:preview` before `npm run build`; without it the preview
bubble shows a "run task widget:build" hint instead of the bot.

| Env            | Where                           | Meaning                                             |
| -------------- | ------------------------------- | --------------------------------------------------- |
| `WEB_CORE_URL` | server, build time for rewrites | Base URL of core (default `http://localhost:8080`). |
| `WEB_BASE_URL` | Playwright                      | App under test (default `http://localhost:3000`).   |
| `MOCK_CORE_*`  | `mock-core/`                    | See `mock-core/README.md`.                          |

## Conventions

- Data never flows through a mock inside app code: the UI always speaks HTTP to core. `mock-core/` is a separate fake core; switching to the real one is only `WEB_CORE_URL`.
- Layers: `components/` presentational primitives (`ui/` is shadcn/ui on Radix; top-level brand and tool-line components), `features/*` feature modules, `lib/` cross-cutting helpers, `hooks/` shared React hooks. Feature components take view props; protocol knowledge lives in one mapper (`features/chat/run-view.ts`).
- Every string comes from `messages/{vi,en}.json` (parity test). Line colours come from `components/lines.ts`; never hand-write a line colour.
- Outcomes surface as toasts through `lib/useNotify.ts` (`success`, `info`, `error`, `problem`): `error(err)` shows the localized catalog message for an `ApiError` code (a network message for anything else) and the request id in mono for 5xx; errors leave after 8s, confirmations after 4s, with Sonner pause-on-hover/focus and a close button. Background tool availability failures stay inline in the composer. No current toast requires a persistent user action. Field-level validation stays in place (`components/ui/Field.tsx`).
- Standard controls come from shadcn/ui (`components.json`, `components/ui/*`); do not hand-roll them. The CLI writes kebab-case file names, so add components in a scratch directory and copy them in as PascalCase.
- Chat endpoints follow `contracts/openapi/core.v1.yaml`; `features/chat/contract.ts` builds their paths.
- S8 (SSE through the rewrite): with the plain `rewrites()`, Next gzips proxied responses for browsers and buffers the whole stream. Core's SSE response must send `Cache-Control: no-cache, no-transform` (the fake core does), or set `compress: false` here. The core stream uses `no-transform` to preserve incremental delivery.

## Common failures

- Labels in English in tests → the app follows `Accept-Language` → Playwright `locale: "vi-VN"` is set in `playwright.config.ts`.
- Chat arrives in one burst instead of streaming → gzip buffering through the rewrite → see S8 note above.
- ESLint crashes with `contextOrFilename.getFilename is not a function` → eslint-plugin-react version detection on ESLint 10 → keep `settings.react.version` pinned in `eslint.config.mjs`.
- `getByRole("alert")` matches two elements → Next's route announcer is also `role="alert"` → scope the locator.

The proxy also matches `/login`: credential-bearing query strings and native POSTs redirect to a clean GET without reading the request body, logging the query, or setting cookies. Secret forms explicitly use POST and guard submission until hydration.
