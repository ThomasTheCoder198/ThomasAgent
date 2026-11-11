# features/chat/evidence

## Purpose

Chat citation/evidence views, document previews and run inspection.

## Entry points

- `EvidencePanel.tsx`: `EvidenceTab`, `EvidencePanel`.
- `preview.ts`: `loadPreview`, `clearPreviewCache`.
- `PreviewView.tsx`: `PreviewView`.
- `RunInspector.tsx`: `RunInspector`.
- `SourceList.tsx`: `SourceList`.
- `useFilePreview.ts`: `PreviewState`, `useFilePreview`.

## Dependencies

- Uses: `@/components/ui/Button`, `@/components/ui/InlineAlert`, `@/components/ui/Sheet`, `@/components/ui/Skeleton`, `@/components/ui/Tabs`, `@/features/inspector/InspectorSkeleton`, `@/features/inspector/InspectorWaterfall`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/chat/evidence
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
