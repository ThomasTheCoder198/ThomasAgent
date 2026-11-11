# app/(workspace)/agents

## Purpose

Next.js route composition for `(workspace)/agents`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/components/ui/InlineAlert`, `@/components/ui/Skeleton`, `@/features/agents/AgentList`, `@/features/agents/AgentListSkeleton`, `@/features/agents/components/NewAgentDialog`, `@/features/agents/server`, `@/features/chat/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- "app/(workspace)/agents"
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
