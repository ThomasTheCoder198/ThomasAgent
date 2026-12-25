# app/(workspace)/orgs/[orgId]/knowledge-bases

## Purpose

Next.js route composition for `(workspace)/orgs/[orgId]/knowledge-bases`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/features/knowledge-bases/components/KbTabs`, `@/features/knowledge-bases/components/KnowledgeBaseDialogs`, `@/features/knowledge-bases/components/KnowledgeBaseList`, `@/features/knowledge-bases/components/KnowledgeBaseSkeletons`, `@/features/knowledge-bases/components/LoadFailure`, `@/features/knowledge-bases/server`, `@/features/knowledge-bases/tabs`, `@/features/shell/PageHeader`, `@/lib/permissions/access`, `@/lib/permissions/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
