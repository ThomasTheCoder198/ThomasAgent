# app/(workspace)/tools/mcp/[serverId]

## Purpose

Next.js route composition for `(workspace)/tools/mcp/[serverId]`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/components/ui/Skeleton`, `@/features/knowledge-bases/components/LoadFailure`, `@/features/orgs/NoOrgState`, `@/features/orgs/server`, `@/features/tools/mcp/McpServerDetail`, `@/features/tools/mcp/server`
- Composition and callers: [parent module](../../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
