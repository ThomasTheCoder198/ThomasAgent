# features/registry

## Purpose

Shared provider/model view types and registry paths for chat, Agent overrides, Settings and fake core. Settings owns management screens and API actions.

## Entry points

- `types.ts`: `Model`, `RoleAssignment`, `ModelChoice`, `REGISTRY_PATHS` and `DEFAULT_CHAT_ROLE`.
- `server.ts`: `loadModelsUntil(wanted, filter)`, the bounded cursor walk for models by id, and `loadNamedModels(wanted)`, the same walk with a failure returned as a value (server components only).
- `components/ModelRowText.tsx`: model labels shared by selectors.

## Dependencies

- Uses: generated `lib/core/api.gen.ts` for `Role`; other registry view types remain explicit frontend shapes.
- Used by: `features/chat`, `features/agents`, `features/settings` and `mock-core/catalog.ts`.

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run test -- features/settings features/chat
```

## Conventions

Role derives from the core schema: chat.default, chat.fast, vision and decision. Model capabilities are independent of assignable roles. Do not hardcode provider/model choices.
