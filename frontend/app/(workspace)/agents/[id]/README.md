# app/(workspace)/agents/[id]

## Purpose

Next.js route composition for `(workspace)/agents/[id]`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/features/agents/AgentSettings`, `@/features/agents/AgentSettingsSkeleton`, `@/features/agents/server`, `@/features/agents/tab-ids`, `@/features/knowledge-bases/components/LoadFailure`, `@/features/orgs/NoOrgState`, `@/features/orgs/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
