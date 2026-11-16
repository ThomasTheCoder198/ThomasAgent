# features/mcpserver/components

## Purpose

Presentation components of the parent feature; API, validation and data hooks stay in the feature module.

## Entry points

- `McpTab.tsx`: `McpTab`.
- `AddressSection.tsx`, `ConnectSection.tsx`, `OutsideFactsSection.tsx`, `KeysSection.tsx`: the four settings rows.
- `KeyTable.tsx`: `KeyTable`. `KeyDialog.tsx`: `KeyDialog`. `KeyRevealDialog.tsx`: `KeyRevealDialog`. `RevokeKeyDialog.tsx`: `RevokeKeyDialog`.

## Dependencies

- Uses: `@/components/ui/*`, `@/components/Pager`; composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
npx vitest run features/mcpserver/components
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
