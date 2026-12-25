# app/(workspace)/settings

## Purpose

Next.js route composition for `(workspace)/settings`; feature modules own page behavior and API access.

## Entry points

- `loading.tsx`.
- `page.tsx`.

## Dependencies

- Uses: `@/components/LoadingStatus`, `@/features/auth/session`, `@/features/jobs/JobsLinkSkeleton`, `@/features/jobs/server`, `@/features/jobs/server-sections`, `@/features/orgs/server`, `@/features/settings/SettingsSkeleton`, `@/features/settings/components/SettingsTabs`, `@/features/settings/server`, `@/features/settings/tabs`, `@/lib/api/loaded`, `@/lib/core/types`, `@/lib/permissions/access`, `@/lib/permissions/server`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- "app/(workspace)/settings"
```

## Conventions

Follow `frontend/AGENTS.md` and the core design system `ifixai.ai-design.md`. Keep loading and failure states consistent with the feature module.
