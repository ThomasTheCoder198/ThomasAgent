# test

## Purpose

Offline regression coverage for loader, frame, preview and public chat transport.

## Entry points

- `api-fetch.test.ts`.
- `chat-client.test.ts`.
- `loader.test.ts`.
- `markdown.test.ts`.
- `preview.test.ts`.
- `types.test.ts`.
- `ui.test.ts`.

## Dependencies

- Uses: Vitest, happy-dom, widget source modules and scripted fetch/stream fixtures.
- Used by: `bun run test` / `task widget:test`; test files are not runtime assets served by core or the frontend.

## Run & test

```bash
cd widget
bun run lint
bun run test
bun run build
```

## Conventions

No operator cookies in public requests. Keep loader/frame size and no-eval gates green; preview assets have a separate build output.
