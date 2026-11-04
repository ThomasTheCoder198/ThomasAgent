# Public widget

## Purpose

Build the small, cookie-free widget loader and same-origin frame assets. This package
owns the browser bundle and its size gates; core owns HTTP serving, CSP and the
origin allowlist. Chat transport and frame UI arrive in tasks 7.6-2 and 7.6-3.

## Entry points

- `src/loader.ts`: classic-script embed entry; reads its own `data-widget-key`.
- `src/frame/main.ts`: ES module frame entry, separate CSS, safe markdown export.
- `build.mjs`: minified ES2020 build and gzip/no-dynamic-code gates.
- `src/types.ts`: type-only aliases of `frontend/lib/core/api.gen.ts`, the existing
  `task gen` output. No copied API contract or runtime frontend dependency.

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

## Common failures

- Size gate fails: inspect dependency cost; do not raise the budget to hide growth.
- Type aliases fail: regenerate the shared contracts with `task gen` before linting.
- Assets missing: run `task widget:build`; the Go embed/Docker stage is owned by 7.3-2.
