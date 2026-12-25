# features/google

## Purpose

Google Docs and Sheets as KB sources (M5.4, ruling R11): the org's one Google connection (Knowledge Bases → Connectors tab →
"Google Drive" row), the `/google/connected` popup page, and the KB page's "Nguồn Google" section with the Picker.
Core owns OAuth, tokens and Drive; the browser only gets a short-lived `drive.file` token for the Picker.

## Entry points

- `contract.ts` — `GOOGLE_PATHS`, `GOOGLE_CONNECTED_MESSAGE`, `GOOGLE_CONNECTOR_ID`,
  popup and polling constants, `driveUrl(source)` (built from the Drive id and kind only).
- `api.ts` — connection, OAuth start, disconnect, Picker config, KB sources list/add/sync/delete.
- `useGoogleConnection.ts` — state (loading / error / ready) and the popup connect: `about:blank` opened on the click,
  then sent to Google; the popup page posts `{type:"google-connected", status, code}` back (same origin) and closes;
  a blocked popup leaves a fallback link (focus back reloads the connection).
- `useGooglePicker.ts` — `loadPicker()` loads `apis.google.com/js/api.js` once per page (a Picker already on
  `window.google.picker` is used as is), `openPicker(picker, config, locale)` resolves the picked Drive id or undefined.
- `useKbSources.ts` — the KB's sources; polls every 3 s while any is `syncing`, at most 2 minutes per change.
- `components/GoogleConnectCard.tsx` — `GoogleConnectionBody`, the body of the Google Drive row on the KB page's **Connectors** tab (`/orgs/{orgId}/knowledge-bases?tab=connectors`; the row shell comes from `features/knowledge-bases/connectors`). States: not configured / none / connected / revoked /
  loading / load failure), disconnect through `ConfirmDelete`.
- `components/GoogleSources.tsx`, `SourceList.tsx`, `AddGoogleSourceButton.tsx` — the KB section, ruled rows with
  `SourceStatusBadge`, the row menu (sync, open in Google, remove), inline reconnect on `auth_required`.
- `components/GoogleConnectedNotice.tsx` — used by `app/google/connected/page.tsx`.

## Dependencies

- Uses: `lib/api/client`, `lib/notify`, `components/ui` (SettingsSection, Badge, DropdownMenu, AlertDialog via
  `components/ConfirmDelete`), `features/knowledge-bases` (`kbFileAnchor`, layout).
- Used by: `features/knowledge-bases/connectors` (the Google Drive row), the KB detail page, `app/google/connected`.

## Run & test

```bash
cd frontend
npx vitest run features/google
```

## Conventions

- Sync answers 202 with no body; `lib/api/client` accepts an empty 202.
- Relative times use `useNow` (next-intl), never the implicit current time.
- The disconnect dialog does not count sources: they are listed per KB only (coordinator 2026-11-22).

## Common failures

- Real Google Picker blocked → the CSP must allow `apis.google.com` scripts and the `docs.google.com` iframe.
- "Kết nối Google" stays disabled → `GoogleConnection.configured` is false (`CORE_GOOGLE_CLIENT_ID` unset).
