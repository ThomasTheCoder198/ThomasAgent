# app/login

## Purpose

Next.js route composition for `login`; feature modules own page behavior and API access.

## Entry points

- `page.tsx` — reads `?next=` and `?error=` and the public providers, composes `LoginOptions` + `LoginForm`.

## Dependencies

- Uses: `@/components/BrandMark`, `@/components/ui/OsWindow`, `@/features/auth/LoginForm`, `@/features/auth/paths`, `@/features/preferences/PreferencesMenu`, `@/lib/search-params`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.

`proxy.ts` handles `/login` before rendering: native POST bodies are discarded with a 303 to `/login` (a server action, such as the language menu, carries `Next-Action` and passes); URLs containing `email` or `password` redirect there without any query. Redirect responses use `no-store` and `no-referrer`. Existing credential-bearing requests may already have reached upstream access logs; this cannot erase old logs or browser history.
