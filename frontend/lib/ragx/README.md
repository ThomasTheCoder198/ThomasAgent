# frontend/lib/ragx

## Purpose

Generated ragx API types and named aliases for the operator console.

## Entry points

- `api.gen.ts` is generated from `contracts/openapi/ragx.v1.yaml` by `npm run gen:ragx-types` in `contracts/` (part of
  `task gen`). Never edit it; it is excluded from prettier and eslint.
- `types.ts` names the schemas the Knowledge Base screens and Evidence Viewer use as generated aliases (rule 3: no
  hand-written copies). `FilePreview`, `PreviewBlock` and `Locator` describe ragx's raw preview and ordered blocks.
- `types.test.ts` pins the aliases with `expectTypeOf`; `bun run typecheck` enforces it.

The browser never calls ragx directly: requests go through core at `/api/v1/orgs/{orgId}/apps/ragx/...`. File bytes go
straight to MinIO with the presigned URL from `UploadTicket`.

The generated schema includes all four M1.3 KB tools and typed manifest definitions. These generated types also describe the claim-scoped tool API; browser access continues through core.

The generated KB types include the creation snapshot `describeImages` (optional on create, required on responses). Rename has its own name-only schema so a rename cannot silently change ingest settings. Existing KB forms still submit names only.

KnowledgeBaseWrite derives its optional defaulted input field from the generated schema with Omit/Partial/Pick; KnowledgeBaseRename aliases the generated name-only schema.

## Dependencies

- Uses: `contracts/openapi/ragx.v1.yaml` through generated `api.gen.ts`.
- Used by: frontend API adapters, feature view models and mock-core fixtures.

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run test -- lib/ragx
```

## Organization deletion

Generated deleteOrg documents 202 acceptance and 404 completion, signed org scope and the id/timestamp-only tombstone exception. Browser org deletion calls core, not ragx directly.
