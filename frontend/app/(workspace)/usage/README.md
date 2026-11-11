# app/(workspace)/usage

## Purpose

Next.js route composition for `(workspace)/usage`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/features/orgs/server`, `@/features/usage/UsageFailed`, `@/features/usage/UsageSkeleton`, `@/features/usage/UsageView`, `@/features/usage/server`, `@/features/usage/usage-range`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- "app/(workspace)/usage"
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
