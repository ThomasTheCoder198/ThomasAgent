# src

## Purpose

Public widget loader and generated API type aliases; frame code owns the chat UI and transport.

## Entry points

- `loader.ts`: `CHAT_LABEL`, `BUBBLE_STYLE`, `FRAME_STYLE`, `installLoader`.
- `messages.ts`: the postMessage types the frame sends the loader.
- `preview/entry.ts`: separate operator preview entry; generated into `frontend/public/widget-preview/`, outside core embedded assets.
- `types.ts`: `WidgetConfigPublic`, `VisitorSessionInput`, `VisitorSession`, `VisitorIdentityInput`, `WidgetConversation`, `WidgetCitationLocator`, `WidgetCitationLocatorViewer`.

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
