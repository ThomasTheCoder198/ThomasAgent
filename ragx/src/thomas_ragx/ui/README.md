# Admin UI

## Purpose
Server-rendered model-config UI at `/ui`: Login, Providers, Models, Roles. Templates call `LLMProviderService` and `AdminService` directly, never ragx's own HTTP API. Direction contract: `.impeccable/surfaces/ragx-ui.md`; design decisions: the "Ragx admin UI" section of `DESIGN.md`.

## Entry points
- `install_ui` — called by `create_app`; mounts `/ui/static`, adds the router and the `/ui` error pages.
- `routes.py` — pages and post/redirect/get actions; `session.py` — session and CSRF dependencies; `i18n.py` — VI/EN catalog.
- `templates/`, `static/ragx.css`, `static/app.js` (theme, drawer, dialogs, pending bar), `static/role-picker.js` (Roles combobox), `role_picker.py`, `messages/{vi,en}.json`.

## Dependencies
- Uses: Jinja2, htmx 2.0.11 (vendored), Lexend and Geist Mono from `@fontsource-variable` 5.3.0 (vendored, OFL), `LLMProviderService`, `AdminService`.
- Used by: `thomas_ragx.api.app`.

## Run & test
```bash
cd ragx
uv run pytest -q tests/unit/test_ui_messages.py tests/integration/test_admin_ui.py tests/integration/test_admin_ui_registry.py
```
Then rebuild with `task up:ragx` and check `/ui` in a browser at 390 px and 1280 px, light and dark, VI and EN.

## Conventions
- Ragx owns its Metro Wayfinding tokens in `static/ragx.css` since 2026-10-15 (owner decision): the frontend uses the core design system (`ifixai.ai-design.md`) and ragx no longer mirrors it, so there is no cross-check test; edit `ragx.css` here. UI-only values live outside `:root` (for example `--target-size: 44px` on `html`, because the 15px root makes `2.75rem` only 41px).
- CSP allows only `'self'`: no inline script or style; `<meta name="htmx-config">` turns off htmx's injected indicator style.
- Every unsafe request carries the CSRF token (hidden field, or `X-CSRF-Token` from `hx-headers`).
- Post/redirect/get with `?notice=` or `?error=<catalog code>&rid=<failing request id>`, so the page shows the id that is in the logs. 5xx codes are logged once and shown as `INTERNAL_ERROR`.
- Errors stay on the page where the action happened. A validation failure also carries its first field as `&field=apiKey&reason=REQUIRED`, shown as the localized `field_error.<field>.<reason>` message when `(field, reason)` is in `i18n.FIELD_ERRORS` (anything else falls back to the catalog message, so a crafted query cannot print a raw key). Sync redirects back to `/ui/providers` on failure and to `/ui/models?provider=<id>&notice=synced&count=<n>` on success.
- A failed add-provider or add-model does not redirect: it re-renders the form with status 400, the typed values and the failing request id. The API key is the one value never sent back.
- Roles model picker (owner decision 2026-11-10, spec §6.4 exception): `role_picker.py` builds each role's options (capable models, assigned first then by name; compact facts text in the page language; `data-free` only when both prices are stated and zero). `roles.html` still renders the plain `<select name="model_id">` (works without JS); `static/role-picker.js` hides it and adds a WAI-ARIA 1.2 combobox (input `role=combobox`, listbox, `aria-activedescendant`; Arrow keys, Enter, Escape, mouse and touch) that filters by case-insensitive substring client-side and writes the choice back to the select. "Not assigned" is listed while nothing is typed. No separate search box.
- Roles form (owner decision 2026-11-10): one `<form>` and one Save for all roles; each select is `model_<role>` (empty = Not assigned). `POST /ui/roles` calls `LLMProviderService.apply_roles`, which skips roles already holding the requested model and applies the rest in one transaction (any failure rolls all back). A failure re-renders the page (status of the error, selections kept, message beside the failing role via `data-role-error`, request id in the banner). `role-picker.js` keeps Save disabled until a select differs from its `data-initial` (the stored assignment); without JS Save stays enabled.
- Providers form: the kind `<select>` carries `data-base-url` (`hidden`, `optional`, `required`) and `data-key-required` on each option, and `app.js` shows, disables and requires the base URL and key fields from them (no inline script; with JS off every field stays). Built-in kinds keep a base URL override in an Advanced disclosure on the Edit form.
- Models page: filters are GET params read as plain strings (`provider`, `capability` in embedding/rerank/chat, `q` name search, `page`), so the empty All value means no filter; `ui_models_page_size` rows per page (OpenRouter alone syncs about 500). The model forms have no dimensions or context fields: the embedding size is measured when the Embedding role is saved (or on Test) and shown read-only.
- The page head links `rel="icon" href="data:,"` so the browser `/favicon.ico` request does not 404 on every load.
- Native controls only. Delete confirms in a native `<dialog>`; edit opens a `<details>` disclosure; Test swaps an inline result under its row; pending is the departing-train bar.
- A message key used in a template must exist in both catalogs (`test_ui_messages.py`).
- Vendored file SHA-256:
  - `vendor/htmx.min.js` d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717
  - `vendor/htmx.LICENSE` d3d2456f76414f2456104660ebd65aff1c04cd7966b942bdabd63f3cdb316a38
  - `fonts/lexend-latin-wght-normal.woff2` b7e7538f59bff1812841d7627f8e49e70fe86438f9f7b397a028c0d05301c874
  - `fonts/lexend-latin-ext-wght-normal.woff2` b5d815d42066da25e5894bdfe47a415e1f79ef436486e3f843b475806d2e613c
  - `fonts/lexend-vietnamese-wght-normal.woff2` aab0b318aab11e9f0bcd21ff9d2b0ff6ad7a3f061a071b53af670d4749d2cba2
  - `fonts/geist-mono-latin-wght-normal.woff2` 684ad5b531f81d43c1e8c7038262d5db7cdc1f68006e04d6c7769efa8d33c8cc
  - `fonts/geist-mono-latin-ext-wght-normal.woff2` 1a189eb997c3e2ece68373e387afaec9e8617424186c4b1ab3cff7c54ba6223b
  - `fonts/OFL-lexend.txt` cdfed8f91b0660b004befb744757918b7c7d40dc2201b6c6d0a86b2fab9408f8
  - `fonts/OFL-geist-mono.txt` cc815ed4fc045f0e991abb10395b7932bd028c6a067deb13316d6002105074e6

## Common failures
- 403 `AUTH_CSRF_INVALID` → stale page after a new login → reload.
- Unstyled page → static files missing from the wheel → check the image contains `thomas_ragx/ui/static`.
- Saving the Embedding role fails with the provider-rejected message → the one-text probe call failed (no key, wrong key, model unavailable); fix the provider on the Providers page and save again.

The role list is derived from registry Role: embedding, vision, chat.fast and rerank. The removed decision role is rejected as VALIDATION_FAILED by POST /ui/roles (the existing error redirect identifies field role); decision remains a selectable model capability.

## Static asset versions (FB-21b)
Templates link assets with `asset_url('ragx.css')`: the URL carries `?v=<12 hex of the file's SHA-256>`, so a browser
that cached an older stylesheet never pairs it with newer markup. Static responses send `Cache-Control: no-cache`
(revalidate via ETag), because fonts are referenced from the CSS without a version.
