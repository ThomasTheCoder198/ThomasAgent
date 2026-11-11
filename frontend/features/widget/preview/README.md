# features/widget/preview

## Purpose

Operator Widget preview loading and theme/size mapping. The transport adapts the widget client to real operator chat/Stop/history routes using the session cookie; it creates no public visitor and does not apply widget origin checks or caps.

## Entry points

- `preview.ts`: `previewConfigOf`, `locatorOf`, `restrictCitations`.
- `previewApi.ts`: `PreviewApi`, `createPreviewApi`.
- `previewBundle.ts`: `PreviewBundle`, `PreviewBundleMissing`, `loadPreviewBundle`.
- `usePreviewFrame.ts`: `usePreviewFrame`.
- `WidgetPreview.tsx`: `WidgetPreview`.

## Dependencies

- Uses: `@/features/chat/contract`, `@/features/chat/evidence/preview`, `@/i18n/config`, `@/lib/api/client`, `@/lib/cn`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/widget/preview
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
