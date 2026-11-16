# features/knowledge-bases/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `ConfirmDelete.tsx`: `ConfirmDelete`.
- `FileList.tsx`: `FileList`.
- `FileRow.tsx`: `FileRow`.
- `FileStatusBadge.tsx`: `FileStatusBadge`.
- `KbPageHeader.tsx`: `KbPageHeader`, `KbPageHeaderSkeleton`.
- `KnowledgeBaseDialogs.tsx`: `RenameKnowledgeBaseDialog`, `NewKnowledgeBaseButton`.
- `KnowledgeBaseHeader.tsx`: `KnowledgeBaseHeader`.
- `KnowledgeBaseList.tsx`: `KnowledgeBaseList`.
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/components/ListStates`, `@/components/Orb`, `@/components/lines`, `@/components/ui/AlertDialog`, `@/components/ui/Badge`, `@/components/ui/Button`, `@/components/ui/Dialog`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/knowledge-bases/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.

## Organization restore window (2026-11-14)

OrgStatusStation test fixtures include the organization lifecycle fields from the generated core contract.
