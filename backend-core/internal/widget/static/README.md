# Widget static assets

## Purpose
Embed the generated widget distribution in the core binary, with placeholders for
local builds that have not built the widget yet.

## Entry points
`Assets()` exposes an fs.FS rooted at dist for the frame controller.

## Dependencies
`widget/build.mjs` produces the manifest, loader and hashed frame JS/CSS.
The core Dockerfile builds them before Go compilation. No runtime filesystem writes.

## Run & test
`task widget:build`; `cd backend-core && go test ./internal/widget/controller`.
Controller tests inject fstest.MapFS rather than relying on local generated files.

## Common failures
Missing, malformed or incomplete manifest: controller serves 503 with no-store and
logs once at construction. Only manifest frame assets can be fetched by filename.
