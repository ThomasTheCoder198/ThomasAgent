# app/(workspace)/settings/jobs

## Purpose

Next.js route composition for `(workspace)/settings/jobs`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/components/LoadingStatus`, `@/components/ui/Button`, `@/features/jobs/JobsFailed`, `@/features/jobs/JobsSkeleton`, `@/features/jobs/JobsView`, `@/features/jobs/server`, `@/features/orgs/CreateOrgButton`, `@/features/orgs/server`, `@/features/settings/contract`, `@/features/shell/EmptyState`, `@/features/shell/PageHeader`, `@/lib/permissions/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
