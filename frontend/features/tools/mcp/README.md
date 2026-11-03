# MCP servers

## Purpose

Manage the selected org's MCP registry using the generated core schema aliases in `types.ts`.

## Entry points

- `McpServerList`, `AddMcpServerDialog`: ruled index and registration.
- `McpServerDetail`: facts, write-only credentials, OAuth, test/refresh, policies and review.
- `api.ts`, `server.ts`: shared browser and server API clients.
- `validation.ts`: core-compatible slug/name/header/secret bounds; core checks its deployment allowlist.
- `format.ts`: explicit UTC check times keep server rendering and browser hydration consistent across time zones. `McpConnection`, `McpToolList`, and `McpServerFields` separate facts, actions, tool rows and form controls.

## Dependencies

Uses shadcn controls, shared ToolRow, line colours, next-intl and useNotify. No secret persistence in the browser. Password drafts clear on close/success. Only MCP_SERVER_NOT_FOUND becomes 404.

## Run & test

`bun run test -- features/tools/mcp features/tools/components/ToolRow.test.tsx`; `bun run typecheck`; `bun run lint`. With dev:mock running, `bun run e2e -- e2e/mcp-servers.spec.ts --workers=1` and mock owner credentials from `e2e/README.md`.

## Conventions and failures

Test reads live availability; Refresh stores definitions. Changed definitions need review; absent tools remain collapsed with disabled controls. MCP has no widget-public switch. OAuth return consumes only the oauth query parameter. The API has no affected-Agent count, so deletion uses the generic Agent warning.

OAuth actions use `authKind` and `status`: `auth_required` and `ok` show Reconnect even when `hasSecret`
is false, because OAuth tokens are separate from the header secret. Unchecked servers show Connect.
