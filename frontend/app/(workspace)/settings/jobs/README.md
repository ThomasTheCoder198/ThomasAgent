# app/(workspace)/settings/jobs

## Purpose

Next.js route composition for `(workspace)/settings/jobs`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/components/ui/Button`, `@/features/jobs/JobsFailed`, `@/features/jobs/JobsSkeleton`, `@/features/jobs/JobsView`, `@/features/jobs/server`, `@/features/orgs/server`, `@/features/shell/EmptyState`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
