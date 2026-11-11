# features/chat/components

## Purpose

Presentation components of the parent feature; API and draft logic stay in the feature module.

## Entry points

- `AgentOrb.tsx`: `OrbTint`, `AgentOrb`, `orbFor`.
- `AgentPicker.tsx`: `canPickAgent`, `AgentPicker`.
- `Answer.tsx`: `Answer`.
- `ApprovalSign.tsx`: `ApprovalDecision`, `ApprovalSign`.
- `AssistantMessage.tsx`: `PendingReply`, `AssistantMessage`, `UserMessage`.
- `ChatHeader.tsx`: `ChatHeader`.
- `ChatHero.tsx`: `HERO_STAGGER_MS`, `heroStep`, `heroStyle`, `HeroIntro`, `HeroSources`.
- `CitationPassage.tsx`: `CitationPassage`.
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/components/ListStates`, `@/components/Orb`, `@/components/lineIcons`, `@/components/lines`, `@/components/ui/Badge`, `@/components/ui/Button`, `@/components/ui/Command`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/chat/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
