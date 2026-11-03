# tools

## Purpose

Manage the selected organization's Custom Apps through core's generated contracts. The ruled index leads to a detail page with immutable versions, immediate policy/public controls, public connection facts, and metadata-only call history.

## Entry points

- `tool-state.ts`: App availability follows active-version membership; MCP/Composio availability follows the generated `missing` field, independently of App versions.

- `mcp/`: MCP registry, status, write-only header credentials, OAuth redirect/return, test/refresh and tool review. `/tools/mcp/[serverId]` uses the selected org. App, MCP and Composio index sections fail independently.
- `composio/`: write-only org key, toolkit chips, session status, meta-tool refresh, shared policy/review rows, live accounts with retry, and confirmed removal. Toolkits constrain discovery rather than preloading tools. Sandbox tools start off per OD-2 with editable policies. DTO aliases come from generated core contracts.

- `contract.ts`: encoded org paths, the manifest byte ceiling, policy values, documentation URL.
- `api.ts`: upload/activate/delete, tool PATCH, source replacement, cursor call history.
- `server.ts`: list and detail loading; only an explicit APP_NOT_FOUND/404 becomes not-found. Signing keys and history fail independently.
- `components/`: index, loading shapes, mutation dialogs, versions, tools, connection and calls.
  Tool rows show Timeout and Failure mode only for Apps; MCP/Composio do not supply those execution settings.
- `/tools`, `/tools/[appId]`: selected-org server routes. `/app-contract.md` serves the shipped developer contract.

## Dependencies

Uses generated `lib/core/types.ts`, shared fetch/CSRF/request-id handling, `useNotify`, next-intl catalogs, and shadcn controls. `WEB_CORE_PUBLIC_URL` optionally supplies core's public origin for JWKS; otherwise the relative path includes guidance. Never infer JWKS from the frontend origin.

## Run & test

Run `bun run test -- features/tools 'app/(workspace)/tools'`, `bun run typecheck`, `bun run lint`. With dev:mock running, `bun run e2e -- tools.spec.ts`. The drift test checks the byte ceiling against core config. Upload validates UTF-8 bytes and extensions locally; core validates manifest semantics. Failed mutations preserve drafts or restore saved values. Calls never display payloads or tokens.

Composio: `bun run test -- features/tools/composio` and `bun run e2e -- e2e/composio.spec.ts` with mock owner environment (`e2e/README.md`). Synthetic keys only; real Composio verification follows 3b.5-3 in a separate verifier step.
