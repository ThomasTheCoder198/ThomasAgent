# Organization SQL predicates

## Purpose
One definition of "this organization is live" for the SQL of every domain that filters by it.

## Entry points
- `Live` — predicate over an `organizations` row aliased `o`: not soft-deleted and not `deleting`. Concatenate it into the query; the alias `o` is required.

## Dependencies
- Uses: nothing.
- Used by: the `organization`, `membership`, `google`, `mcp`, `mcpserver` and `widget` repositories.

## Run & test
```bash
cd backend-core
go test ./internal/platform/orgsql -count=1
```

## Conventions
`organization/model.RagxStatusDeleting` names the same status; the test fails if the two drift.

## Common failures
- `missing FROM-clause entry for table "o"` → the query did not alias `organizations` as `o`.
