# frontend/lib/core

## Purpose

Core API types for the operator console and widget clients.

The generated file also describes the widget listener's static loader, frame
HTML and hashed asset routes. These do not use the operator session or JSON envelopes.

## Entry points

- `api.gen.ts` is generated from `contracts/openapi/core.v1.yaml` by `npm run gen:core-types` in `contracts/` (part
  of `task gen`). Never edit it; it is excluded from prettier and eslint.
- `types.ts` names the schemas the Agents, chat and Settings screens use (rule 3: no hand-written copies).
- `types.test.ts` pins the aliases with `expectTypeOf`; `npm run typecheck` enforces it.

`ChatRequest`, `SteerRequest`, `SteerAccepted`, `RunStopAccepted`, `RunUsage` and `CitationLocator` are generated
aliases like the rest (the provisional hand-written block of ruling F2c1-1 is gone). `CitationLocator.fileVersion` is
numeric, matching ragx's file version and the preview comparison.

The M0.2 registry types in `features/registry/types.ts` are still hand-written: their OpenAPI properties are all
optional, and aliasing them would ripple through every screen. They move here once those properties are marked
required in the contract.

Role now permits only chat.default, chat.fast, vision and decision; AgentModelOverrides permits chat.default, chat.fast and vision. The generated schema remains the source for registry Role.

## Dependencies

- Uses: `contracts/openapi/core.v1.yaml` through generated `api.gen.ts`.
- Used by: frontend API adapters, feature view models and mock-core fixtures.

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run test -- lib/core
```

## Organization deletion

Generated Organization.ragxStatus includes deleting, and deleteOrganization requires confirmName and returns 202 with the organization.

## Organization restore window (2026-11-14)

Generated organization types include restore, deleted listing and lifecycle timestamps/retention seconds.
