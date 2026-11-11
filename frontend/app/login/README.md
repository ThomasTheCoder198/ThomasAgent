# app/login

## Purpose

Next.js route composition for `login`; feature modules own page behavior and API access.

## Entry points

- `page.tsx`.

## Dependencies

- Uses: `@/components/BrandMark`, `@/components/ui/OsWindow`, `@/features/auth/LoginForm`, `@/features/auth/paths`, `@/features/preferences/PreferencesMenu`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
