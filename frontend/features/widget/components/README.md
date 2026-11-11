# features/widget/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `AccentColorControl.tsx`: `ACCENT_PRESETS`, `AccentColorControl`.
- `EmbedSection.tsx`: `EmbedSection`.
- `OriginsField.tsx`: `OriginsField`.
- `UnitInput.tsx`: `UnitInput`.
- `WidgetForm.tsx`: `WidgetForm`.
- `WidgetTab.tsx`: `WidgetTab`.

## Dependencies

- Uses: `@/components/ui/AlertDialog`, `@/components/ui/Button`, `@/components/ui/Field`, `@/components/ui/InlineAlert`, `@/components/ui/Input`, `@/components/ui/SaveBar`, `@/components/ui/SegmentedChoice`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/widget/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
