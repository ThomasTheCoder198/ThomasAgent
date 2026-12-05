# permission

## Purpose
Org permission codes (`<group>.<action>`) and the `Set` type that normalizes, compares and stores them. It does not load a member's set, check a route or know about HTTP; `internal/membership` and the route labels do that.

## Entry points
- `codes_gen.go` — generated from `contracts/permissions.json` by `task gen`: `Code`, one constant per code (`ChatUse`, `AgentsRead`, `KnowledgeBasesUpdate`, `MCPKeysRead`, …), `All`, `Requires` (explicit dependencies only) and `AppProxyGroups` (first path segment of an app proxy request → group). Never edited.
- `set.go` — `Set`, `Normalize`, `Has`, `Covers`, `Strings`, `GroupOf`, `ActionOf`.

## Dependencies
- Uses: `internal/errors` (`FieldError` for an unknown code).
- Used by: `internal/membership` (stored sets, delegation rule), route labels and `RequirePermission`, the app proxy.

## Run & test
```bash
task gen
cd backend-core && go test ./internal/platform/permission/...
```

## Conventions
- `Normalize` is the only way to build a stored set: it adds each group's `read` for any other action of that group, adds `Requires` transitively, and rejects unknown codes with `VALIDATION_FAILED` on field `permissions`. `Strings()` is sorted, the form kept in `org_members.permissions`.
- `Covers` is the delegation rule: a member may grant or edit only sets their own set covers.
- Constants spell the `mcp` word as `MCP` (`MCPKeysRead`), as the error catalog does.
- `TestDriftWithJSON` fails when `codes_gen.go` and `permissions.json` differ; run `task gen`.

## Common failures
- `TestDriftWithJSON` red → `permissions.json` changed without regenerating → run `task gen` and commit the generated files.
- `VALIDATION_FAILED` on `permissions` → a code is not in the catalog (typo, or a removed code still stored) → fix the input or the data.
