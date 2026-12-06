# Public widget

## Purpose

Docker uses this folder as the named `widget-source` build context; `.dockerignore`
excludes local node_modules. Its Node stage installs bun.lock with --frozen-lockfile
and supplies generated shared error codes through a separate widget-contracts
context. Core embeds the resulting dist; see backend-core/internal/widget/static.

Build the small, cookie-free widget loader and same-origin frame assets. This package
owns the browser bundle and its size gates; core owns HTTP serving, CSP and the
origin allowlist. The hand-written chat transport and the frame UI (task 7.6-3) are included.

## Entry points

- `src/loader.ts`: classic-script embed entry; reads its own `data-widget-key`.
- `src/frame/main.ts`: ES module frame entry, separate CSS, safe markdown export.
- `build.mjs`: minified ES2020 build and gzip/no-dynamic-code gates.
- `src/types.ts`: type-only aliases of `frontend/lib/core/api.gen.ts`, the existing
  `task gen` output. No copied API contract or runtime frontend dependency.
- `src/frame/ui/`: `app.ts` (DOM chat UI behind `FrameServices`), `citations.ts` (marker → section
  pills), `boot.ts` (config, session, parent messages). `src/frame/i18n.ts`: vi/en strings and locale
  choice (config locale, then `navigator.language`). Design: `.impeccable/surfaces/widget.md`.
- `src/preview/`: the operator console's Widget preview. `mount.ts` draws the same frame UI in a shadow root (frame CSS with
  `:root` moved to the host and the dark query pinned to the console theme); `entry.ts` is the ES-module entry that also re-exports
  `createChatClient`, `responseError` and the loader's bubble/frame styles. `bun run build:preview` (`task widget:preview`; also part of
  `bun run build`) writes `preview.<hash>.js` + `manifest.json` to `frontend/public/widget-preview/` (gitignored). It has no size budget
  and the visitor frame does not import it.
- `src/frame/client/`: cookie-free visitor sessions, public API and SSE chat client.
  Frame exports include the client factories so bundle checks measure the transport.

## Dependencies

- Uses: micromark, esbuild, TypeScript, Vitest and happy-dom; exact registry pins and
  `bun.lock`. micromark escapes raw HTML and disables dangerous link protocols;
  keep both `allowDangerous*` options false.
- Used by: core's widget static server and Docker build (task 7.3-2).

## Run & test

```sh
cd widget && bun install --frozen-lockfile
cd ..
task widget:test
task widget:lint
task widget:build
```

## Conventions

- Output: `backend-core/internal/widget/static/dist/loader.js`, `frame.<hash>.js`,
  `frame.<hash>.css`, `manifest.json`. Manifest shape:
  `{ "loader": "loader.js", "frame": { "js": "frame.<hash>.js", "css": "frame.<hash>.css" } }`.
  Core links frame JS using `<script type="module" src="…">` and CSS using `<link>`.
- Budgets: loader ≤ 2,048 bytes gzip; separately gzipped frame JS + CSS ≤ 25,600
  bytes total (gzip level 9). Markdown safety code is included in the frame bundle.
  Build fails before replacing assets on budget or `eval(`/`new Function` violations.
- No iframe sandbox: core serves frame and API from the dedicated widget origin;
  the frame must retain that origin for fetch and storage. Core's `frame-ancestors`
  CSP and checked parent origin enforce embedding policy. No cookies are needed.
- Loader messages require both the widget origin and the exact frame window.
  Inline styles affect only injected elements; no stylesheet is added to the host.
  Reduced motion shortens the colour transition and introduces no travel.
- Create the session with `createSession({ ...readFrameMeta(), locale })`, then
  `new WidgetApi(key, session, fetch, locale)` and `createChatClient(api)`. The
  `thomas-widget` meta supplies the checked embedding origin. `onChange` supplies
  snapshots and returns an unsubscribe function; `state.requiresIdentity` asks the
  UI to show its identity form. Call `session.dispose()` when the frame unmounts.
- Only `{visitorId, credential}` is persisted under `thomas-widget:<key>`; tokens
  stay in memory. Blocked storage falls back to memory for this frame load. Refresh
  runs 60 seconds before expiry and is also checked on requests (for suspended
  frames); a public API 401 triggers one refresh/retry. Invalid stored credentials
  create a fresh visitor. Requests omit cookies and carry fresh request IDs.
- SSE uses `TextDecoderStream` or a `TextDecoder` byte loop. A missing terminal
  event marks the reply interrupted and reloads the stored conversation after
  `CHAT_RELOAD_DELAY_MS`. There is no stream resume request. If the response has
  no conversation ID, public list/read routes locate the conversation by its
  message IDs; a response ID header or start metadata can avoid these reads.
- Error text is selected locally from catalog codes (VI/EN), never from raw
  provider messages. HTTP `Retry-After` / `retryAfterSeconds` drives rate-limit text.

## Common failures

- Frame budget is tight (~25.0/25.6 KB): `build.mjs` trims micromark's html/image/definition constructs (same
  list disabled at runtime in `markdown.ts`) and `client/error-codes.ts` bundles only the codes the
  frame uses. No font file is shipped (see widget.md). Check `bun run build` before adding UI.
- Size gate fails: inspect dependency cost; do not raise the budget to hide growth.
- Type aliases fail: regenerate the shared contracts with `task gen` before linting.
- Assets missing: run `task widget:build`; the Go embed/Docker stage is owned by 7.3-2.

## Blank chat on every load

The frame draws a `pageSessionId` (`crypto.randomUUID()`, memory only) per page load and sends it with every session request. Core binds a conversation to that page session, so a reload shows an empty chat and the visitor cannot reopen earlier chats; the visitor identity, spend caps and "erase my data" still work from `localStorage`.
