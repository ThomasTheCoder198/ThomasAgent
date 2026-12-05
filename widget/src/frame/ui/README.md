# Frame UI

## Purpose

The visitor-facing chat inside the widget iframe: header, messages, citation pills and sheet,
composer, identity form, erase confirm. Plain DOM, no framework (frame budget is 25.6 KB gzip).

## Entry points

- `app.ts`: `mountApp(root, deps)`; `deps.services` (`FrameServices`) is the only door to the
  network and the parent window, so tests inject fakes.
- `citations.ts`: sanitised markdown plus `[n]` / `[n.k]` → section pills (collapsed `×N`).
- `boot.ts`: reads the frame meta, config and session, wires services, posts close/unread to the
  parent origin, starts a blank chat on every load (no conversation list is read). Runs only where `#app` and the meta tag exist.

## Dependencies

Uses `../client` (transport), `../markdown`, `../i18n`. Used by `../main.ts`.

## Run & test

```bash
cd widget
bun run lint
bun run test test/ui.test.ts
bun run build
```

## Conventions

Message text reaches the DOM via `textContent` or `renderMarkdown` only. Assistant rows are
reused per message id and rewritten only when their text changes, so `aria-live` announces
increments, not the whole log. Design rules: `.impeccable/surfaces/widget.md`.

## Common failures

Bundle over budget: see the widget README. Pill missing: the marker's `source-document` part
(`providerMetadata.thomas.n`) was not in that assistant message.
