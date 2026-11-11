# i18n

## Purpose

Locale configuration and next-intl server message loading for Vietnamese and English.

## Entry points

- `config.ts`: `LOCALE_COOKIE`, `locales`, `Locale`, `defaultLocale`, `isLocale`.
- `request.ts`.

## Dependencies

- Uses: Next `cookies`/`headers`, `next-intl/server` and `messages/{vi,en}.json`. Cookie locale takes priority over the Accept-Language prefix, then the default locale.
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
