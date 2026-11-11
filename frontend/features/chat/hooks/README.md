# features/chat/hooks

## Purpose

Chat rendering hooks, including smoothing streamed text.

## Entry points

- `useSmoothText.ts`: `REVEAL_MIN_CHARS`, `REVEAL_BACKLOG_RATIO`, `REVEAL_DRAIN_MS`, `nextReveal`, `useSmoothText`.

## Dependencies

- Uses: `@/hooks/useMediaQuery`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- features/chat/hooks
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
