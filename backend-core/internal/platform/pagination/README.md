# platform/pagination

## Purpose
The one cursor-paging helper of core (plan D1). It parses `cursor` + `limit`, encodes and decodes the opaque keyset cursor, and turns `limit+1` rows into a page with the next cursor. It does not know SQL or any domain: each repository owns its keyset `WHERE`/`ORDER BY`.

## Entry points
- `FromQuery(ctx, Limits)` / `Parse(cursor, limit, Limits)` — every list controller. An empty limit is `Limits.Default`; a limit outside `1..Limits.Max` is `VALIDATION_FAILED` with field `limit` (`INVALID`).
- `Params.Fetch()` — rows a repository must read (`limit+1`). **The service passes `Fetch()` to the repository; repositories apply it as a plain `LIMIT`.** Nothing else adds the extra row.
- `Trim(rows, params, cursorOf)` → `Page[T]{Items, NextCursor}`; `Page.Info(params)` → `httpx.PageInfo` for `httpx.RespondPage` (`meta.page {cursor, limit}`, cursor `null` on the last page). `Items` is never nil.
- `Encode(key, id)` / `Decode(cursor)` — `base64url("<key>|<id>")`. `EncodeTime` / `DecodeTime` use an RFC3339Nano UTC timestamp as the key (the format conversations, eval candidates, tool calls and widget visitors already used, so old cursors still decode). `Decode` splits on the **last** `|`, so a name key may contain one; ids never do. A bad cursor is `VALIDATION_FAILED` on `cursor`.
- `DecodeTimeID(cursor)` — `DecodeTime` for a list whose ids are uuids; an id that is not one is `VALIDATION_FAILED` on `cursor`, so it never reaches a `::uuid` cast.
- `SearchPattern(q)` / `EscapeLike` — the `ILIKE` argument of the optional `q` "name contains" filter (`QueryText`). `%`, `_` and `\` in `q` are literal.

## Dependencies
- Uses: `internal/errors`, `platform/httpx` (`PageInfo`), gin, `google/uuid`.
- Used by: the controllers/services of conversation, eval, customapp, widget, organization, agent, attachment, llmprovider, mcp, mcpserver, composio, and the google source repository.

## Run & test
```bash
go test ./internal/platform/pagination
```

## Conventions
- Bounds: `config.PaginationConfig` (`CORE_PAGINATION_DEFAULT_LIMIT` 100, `CORE_PAGINATION_MAX_LIMIT` 200) for lists without limits of their own. Conversations (`CORE_CONVERSATION_PAGE_*`, 30/100), eval candidates (same) and tool calls (`CORE_CUSTOM_APP_TOOL_CALLS_PAGE_*`, 50/200) pass their own `Limits`.
- Every list has a total order ending in the id; the keyset comparison must use the same expressions as `ORDER BY` (orgs: `lower(name), id`; the cursor holds the raw name).
- Internal callers that need the whole set never page over HTTP: they use a dedicated method (`OrganizationService.ListOrganizations`, `AgentService.ListAll`).
- Fixed enumerations stay unpaged: `/model-roles`, `/orgs/{id}/model-roles`, `/budget`, `/apps/signing-keys`.

## Common failures
- `VALIDATION_FAILED` on `limit` → not an integer, below 1 or above the endpoint's maximum.
- `VALIDATION_FAILED` on `cursor` → not produced by this API for this list (or the id part is not the expected id type).


## FB-1b collections
`FromSlice` applies the same opaque keyset protocol to already materialized aggregate rows. It clones/sorts by `(key,id)`, seeks strictly after the cursor, then takes limit+1; it is used by usage breakdowns, not message/tool SQL readers.
