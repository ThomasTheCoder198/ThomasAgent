# features/agents/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `AgentHeader.tsx`: `AgentHeader`.
- `AgentMeta.tsx`: `AgentMeta`.
- `DeleteAgentSection.tsx`: `DeleteAgentSection`.
- `KbPicker.tsx`: `KbPicker`.
- `KnowledgeTab.tsx`: `KnowledgeTab`.
- `ModelsTab.tsx`: `ModelsTab`.
- `NewAgentDialog.tsx`: `NewAgentDialog`, `NewAgentButton`.
- `tabs.tsx`: `TabProps`, `OverviewTab`, `InstructionsTab`.
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/components/LineBadge`, `@/components/LineDots`, `@/components/ListStates`, `@/components/lines`, `@/components/ui/Badge`, `@/components/ui/Button`, `@/components/ui/Command`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/agents/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
