# lib/permissions

## Purpose
The org permission catalog for the web app and the helpers that normalize and test a permission set. The server stays the authority; the UI only hides what a member cannot do.

## Entry points
- `catalog.gen.ts` — generated from `contracts/permissions.json` by `task gen`, never edited: `PERMISSION_CODES`, `PermissionCode`, `PERMISSION_ACTIONS`, `PERMISSION_GROUPS` (key, actions, VI/EN label and description), `PRESETS`, `REQUIRES` (explicit dependencies only) and `APP_PROXY_GROUPS`.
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
`set.test.ts` reads `contracts/permissions.json` and fails when `catalog.gen.ts` drifts. `catalog.gen.ts` is formatted so Prettier leaves it unchanged; the generator owns that layout.

## Common failures
- Drift test red → `permissions.json` changed without regenerating → run `task gen`.
