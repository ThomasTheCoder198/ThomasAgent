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

## Gating the UI (RBAC C3)

- `nav.ts` — `canSeeNav(access, key)`: Agents ← `agents.read`, Knowledge Base ← `knowledge_bases.read`, Tools ← `tools.read`, Usage ← `usage.read`, Settings ← admin or `members.read`. The workspace layout filters the rail with it; a hidden item leaves no gap.
- `server.ts` — `getAccess(orgId)` and `requireCan(orgId, code)` (a page the caller cannot read renders the 404 state). One `/auth/me` per request (`getMe` is `cache`d).
- `useCan` / `useIsPlatformAdmin` / `useAccess` hide controls: a control the caller lacks is **not rendered** (never disabled). Form fields of a profile without `*.update` are shown read-only with no Save bar.
- Platform data (models, providers, roles, budget, signing keys, jobs summary) is requested only for the platform admin; loaders take an `Access` and skip the call for a member.
- Tests: `testing.tsx` (`AsMember`, `AsAdmin`, `presetSet`) wraps a component in a provider; `test-admin.ts` stands in for `useCan` in tests that drive controls as the admin.

## Members matrix (RBAC C4)

`features/members` renders `PERMISSION_GROUPS`, `PRESETS` and `normalize` as the permission matrix; see its README for how locks follow `REQUIRES` and the actor's own set.
