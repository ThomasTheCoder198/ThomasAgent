# app/(workspace)/tools/[appId]

## Purpose

Next.js route composition for `(workspace)/tools/[appId]`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `not-found.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/features/knowledge-bases/components/LoadFailure`, `@/features/orgs/NoOrgState`, `@/features/orgs/server`, `@/features/shell/EmptyState`, `@/features/tools/components/AppDetail`, `@/features/tools/components/AppListSkeleton`, `@/features/tools/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
