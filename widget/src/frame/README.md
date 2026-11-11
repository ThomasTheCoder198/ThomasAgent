# src/frame

## Purpose

Widget iframe entry, safe Markdown rendering and locale messages.

## Entry points

- `i18n.ts`: `pickLocale`, `Strings`, `strings`.
- `main.ts`.
- `markdown.ts`: `renderMarkdown`.

## Dependencies

- Uses: Browser DOM, fetch/streams and generated core API types.
- Used by: Core widget static serving and the operator console preview; see `widget/README.md`.

## Run & test

```bash
cd widget
bun run lint
bun run test
bun run build
```

## Conventions

No operator cookies in public requests. Keep loader/frame size and no-eval gates green; preview assets have a separate build output.
