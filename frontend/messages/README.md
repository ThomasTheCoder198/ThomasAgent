# messages

## Purpose

Vietnamese and English operator-console translations with parity and non-empty-value checks.

## Entry points

- `en.json`, `vi.json`: runtime operator-console translations loaded by `i18n/request.ts`.
- `messages.test.ts`: locale key parity and non-empty string checks.

## Dependencies

- Uses: `next-intl` in consumers; Vitest only for the parity/non-empty checks.
- Used by: `i18n/request.ts` and frontend components through translation namespaces.
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- messages
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.

## Organization deletion

orgs contains English/Vietnamese delete confirmation, exact-name validation, accepted feedback and deleting status copy.

## Organization restore window (2026-11-14)

Organization deletion/restore copy is available in English and Vietnamese; deletion days come from API retention seconds.
