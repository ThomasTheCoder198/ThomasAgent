# lib/permissions

## Purpose

The org permission catalog for the web app and the helpers that normalize and test a permission set. The server stays the authority; the UI only hides what a member cannot do.

## Entry points

- `catalog.gen.ts` — generated from `contracts/permissions.json` by `task gen`, never edited: `PERMISSION_CODES`, `PermissionCode`, `PERMISSION_ACTIONS`, `PERMISSION_GROUPS` (key, actions, VI/EN label and description), `PRESETS`, `REQUIRES` (explicit dependencies only) and `APP_PROXY_GROUPS`.
- `access.ts` — `accessFor(me, orgId)` (the platform admin holds everything; a member holds the membership of that org, else nothing) and `canAccess(access, code)`.
- `PermissionsProvider.tsx` / `useCan.ts` — client context set by `app/(workspace)/layout.tsx` for the current org: `useCan(code)` and `useIsPlatformAdmin()`. Without a provider nobody can do anything.
- `server.ts` — `canServer(me, orgId, code)` for server components and loaders, the same answer as `useCan`.
- `set.ts` — `normalize(codes)` (same closure as core's `permission.Normalize`: group `read` plus `REQUIRES`, sorted, throws `UnknownPermissionError` for an unknown code) and `can(set, code)`.

## Dependencies

- Uses: nothing outside this folder.
- Used by: the session and permissions context, shell gating and the Members matrix (later RBAC tasks).

## Run & test

```bash
task gen
cd frontend && npm run test -- lib/permissions
```

## Conventions

The UI only hides: core stays the authority and answers `FORBIDDEN` (missing code) or `NOT_FOUND` (foreign org). `catalog.gen.ts` is in `.prettierignore` like the other generated files. `set.ts` imports `./catalog.gen.ts` with its extension so mock-core can run it under Node.

`set.test.ts` reads `contracts/permissions.json` and fails when `catalog.gen.ts` drifts.

## Common failures

- Drift test red → `permissions.json` changed without regenerating → run `task gen`.
