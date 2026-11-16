# features/settings/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `CapabilityDialog.tsx`: `CapabilityDialog`.
- `ManualModelDialog.tsx`: `ManualModelDialog`.
- `ModelCombobox.tsx`: `ModelCombobox`.
- `ModelDeleteDialog.tsx`: `ModelDeleteDialog`.
- `ModelEditDialog.tsx`: `ModelEditDialog`.
- `ModelFormFields.tsx`: `EditedState`, `ModelFormFields`.
- `ProviderDialog.tsx`: `ProviderDialog`.
- `ProviderFormFields.tsx`: `ProviderFormFields`.
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/components/ListStates`, `@/components/ui/AlertDialog`, `@/components/ui/Badge`, `@/components/ui/Button`, `@/components/ui/Command`, `@/components/ui/Dialog`, `@/components/ui/DropdownMenu`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/settings/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.

`ProviderDialog` uses `method="post"` and disables both save actions until hydration so API keys cannot enter a native GET query. API key drafts remain write-only.
