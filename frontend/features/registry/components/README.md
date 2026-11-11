# features/registry/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `ModelRowText.tsx`: `ModelRowText`.

## Dependencies

- Uses: `@/features/registry/types`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
