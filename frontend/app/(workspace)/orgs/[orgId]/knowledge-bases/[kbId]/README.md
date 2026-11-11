# app/(workspace)/orgs/[orgId]/knowledge-bases/[kbId]

## Purpose

Next.js route composition for `(workspace)/orgs/[orgId]/knowledge-bases/[kbId]`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/features/knowledge-bases/components/FileList`, `@/features/knowledge-bases/components/KbPageHeader`, `@/features/knowledge-bases/components/KnowledgeBaseHeader`, `@/features/knowledge-bases/components/KnowledgeBaseSkeletons`, `@/features/knowledge-bases/components/LoadFailure`, `@/features/knowledge-bases/layout`, `@/features/knowledge-bases/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
