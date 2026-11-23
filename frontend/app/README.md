# app

## Purpose

Next.js routes and route boundaries for the ThomasAgent frontend. The root layout owns locale and theme providers.

## Entry points

- `layout.tsx` — root document and providers.
- `globals.css` — shared theme tokens and the desktop toast clearance while the shared SaveBar is visible.
- `loading.tsx`, `error.tsx`, `not-found.tsx` — full-viewport states while a layout loads, when it fails, and for unknown URLs.
- `manifest.ts`, `icon.png`, `apple-icon.png` — web app manifest and icons; `sw.ts` + `serwist/[path]/route.ts` — the service worker served at `/serwist/sw.js`; `offline/` — the page a failed navigation falls back to (`features/pwa`).
- `google/connected/` — the Google OAuth popup's landing page (`CORE_GOOGLE_CONNECTED_URL`): reads `status`/`code`, posts them to its opener and closes (`features/google`).
- `login/` — the sign-in hero: a centred column with a Newsreader title (`features/auth`).
- `(workspace)/` — authenticated workspace shell and its route states.
- `(workspace)/orgs/[orgId]/` — an organization's routes. `layout.tsx` answers 404 for an unknown org and shows the pending/failed station until ragx has prepared it; `knowledge-bases` is the KB list and `knowledge-bases/[kbId]` a KB's documents (`features/knowledge-bases`) and its Google sources (`features/google`). `(workspace)/knowledge-bases` only redirects to the current org's list.

## Dependencies

- Uses `features/shell`, `features/auth`, and `messages/`.

## Run & test

Run `npm run lint`, `npm run typecheck`, and `npm run e2e` from `frontend/`.
