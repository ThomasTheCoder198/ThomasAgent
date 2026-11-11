# src/preview

## Purpose

Operator-console preview adapter that mounts the frame UI into a shadow root.

## Entry points

- `entry.ts`: `mount`.
- `mount.ts`: `adaptFrameCss`, `mountPreview`.

## Dependencies

- Uses: frame UI `mountApp`/`AppDeps`, the shared chat client and frame CSS, isolated in a Shadow DOM.
- Used by: `frontend/features/widget/preview` through the generated `frontend/public/widget-preview/` bundle. Core embeds the separate public loader/frame output, not this preview bundle.

## Run & test

```bash
cd widget
bun run lint
bun run test
bun run build
```

## Conventions

No operator cookies in public requests. Keep loader/frame size and no-eval gates green; preview assets have a separate build output.
