# app/(workspace)/chat

## Purpose

Next.js route composition for `(workspace)/chat`; feature modules own page behavior and API access.

## Entry points

- `page.tsx`.

## Dependencies

- Uses: `@/features/chat/ChatPage`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- "app/(workspace)/chat"
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
