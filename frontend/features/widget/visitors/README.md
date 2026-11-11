# features/widget/visitors

## Purpose

Operator visitor paging, transcripts and erase controls for the Agent Widget tab.

## Entry points

- `label.ts`: `visitorLabel`.
- `RemoteBoundary.tsx`: `RemoteBoundary`.
- `Transcript.tsx`: `Transcript`.
- `useConversations.ts`: `Remote`, `useRemote`.
- `useVisitorPages.ts`: `VisitorPages`, `useVisitorPages`.
- `VisitorDetail.tsx`: `VisitorDetail`.
- `VisitorList.tsx`: `VisitorList`.
- `VisitorsSection.tsx`: `VisitorsSection`.

## Dependencies

- Uses: `@/components/ui/Button`, `@/components/ui/InlineAlert`, `@/components/ui/SettingsSection`, `@/components/ui/Skeleton`, `@/components/ui/Table`, `@/features/chat/components/AssistantMessage`, `@/features/chat/contract`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/widget/visitors
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
