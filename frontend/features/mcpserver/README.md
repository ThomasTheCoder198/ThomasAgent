# features/mcpserver

## Purpose

The operator's "MCP server" tab on an Agent (`/agents/{id}?tab=mcp`): the Agent's MCP address, its access keys (create, edit, revoke),
the `claude mcp add` command, and what an outside caller gets. This is the Agent exposed **as** an MCP server.
The Tools-page feature that connects core to outside MCP servers is the separate "MCP client"; the two must not be mixed up in the UI.

Core's API (operator only, `RequireOrg`): `GET|POST /api/v1/orgs/{orgId}/agents/{agentId}/mcp-keys`,
`PATCH …/{keyId}`, `POST …/{keyId}/revoke`. Types come from `lib/core/api.gen.ts` (`McpKey`, `McpKeyInput`, `McpKeyPatch`,
`McpKeyCreated`, `McpKeyList`). Direction contract: `.impeccable/surfaces/agent-mcp.md`; spec §8 of
`docs/superpowers/specs/2026-11-12-agent-mcp-server-design.md`.

## Entry points

- `components/McpTab.tsx` — the tab: intro line, then `AddressSection`, `KeysSection`, `ConnectSection`, `OutsideFactsSection`; owns which dialog is open and returns focus to the control that opened it. A load failure replaces the rows with one `InlineAlert` + request id + Retry.
- `components/KeysSection.tsx` / `KeyTable.tsx` — the tab's only primary button ("Create key", disabled with its reason while `serverEnabled` is false) and the ruled table: name + status `Badge`, mono key prefix, today's calls and spend / cap, last used (hidden below `sm`), a ⋯ menu (Edit, Revoke; none on a revoked key). Client-side `Pager` above 10 keys.
- `components/KeyDialog.tsx` — create and edit form; client validation mirrors core, core's field errors and `MCP_KEY_NAME_CONFLICT` show under the field. Edit sends only changed fields.
- `components/KeyRevealDialog.tsx` — the secret, shown once. It has no close button and ignores Escape and outside presses; only "I saved the key" closes it.
- `components/RevokeKeyDialog.tsx` — `AlertDialog` naming the consequence; stays open while the request runs or fails.
- `api.ts`, `contract.ts` — `listMcpKeys`, `createMcpKey`, `updateMcpKey`, `revokeMcpKey`, the paths and the mirrored bounds.
- `draft.ts` — `validateKeyDraft`, `toInput`, `toPatch`, `claudeCommand(slug, endpointUrl, secret?)`, `slugOf` (Agent name → lower-case, accents stripped, non-alphanumerics → `-`).
- `useMcpKeys.ts` — loads every page of the (capped) key list once, overlays what create/edit/revoke return; `useCopy.ts` — clipboard + toast.
- `mock-core/mcp-keys.ts` — the fake core for these routes; `POST /__mock/mcp-keys?mode=ok|disabled|error|empty|many` switches the state a browser check needs.

## Dependencies

- Uses: `components/ui` (`SettingsSection`, `Table`, `Badge`, `Button`, `Dialog`, `AlertDialog`, `DropdownMenu`, `Field`, `Input`, `Select`, `InlineAlert`, `Skeleton`), `components/Pager`, `features/budget/usd-input` (cap parsing), `features/widget` (`useRemote`, `UnitInput`), `lib/notify`/`useNotify`.
- Used by: `features/agents/AgentSettings.tsx` (tab `mcp`).

## Run & test

```bash
cd frontend
npx vitest run features/mcpserver
npm run lint && npm run typecheck
npm run dev:mock   # then open /agents/<id>?tab=mcp
```

## Conventions

- Empty rate = the platform default, empty cap = no cap (sent as `null`); the cap must be above zero, the rate an integer 1..600, the name 1..80 characters, an expiry in the future.
- The secret exists only in the reveal dialog's state; it is never stored, logged or put in a toast.
- Strings are in the `mcpServer` namespace of `messages/{vi,en}.json`.

## Common failures

- "Could not load MCP keys" with a request id → core down or the Agent is gone → Retry; quote the request id.
- Create is disabled with "…turned off on this system" → core runs with `CORE_MCP_SERVER_ENABLED=false` → enable it in the core deployment config; keys can still be listed.
