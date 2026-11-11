# Generated widget assets

## Purpose

Build output embedded into the core binary; generated assets are ignored by Git.

## Entry points

- `loader.js`, hashed frame JS/CSS and `manifest.json`: written by `widget/build.mjs`.
- The parent package embeds this directory for the widget controller.

## Dependencies

- Uses: the widget build, its pinned dependencies and generated shared error codes.
- Used by: `internal/widget/static` and core's widget listener.

## Run & test

From the repository root:

```bash
task widget:build
```

## Common failures

A missing or incomplete manifest makes widget static routes return 503. Build assets before local Go compilation; Docker runs the widget build before compiling core.
