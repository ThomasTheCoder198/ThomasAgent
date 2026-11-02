# Tools routes

## Purpose

Server-rendered selected-org Tools index and Custom Apps/MCP detail. Loading skeletons mirror each route; missing resources and recoverable core failures remain distinct.

## Entry points

`page.tsx` independently loads the org's Apps, MCP servers and Composio settings. Composio controls include write-only key setup, toolkit editing, meta tools and live accounts. `[appId]/page.tsx` awaits dynamic params and loads detail, keys and calls. `[appId]/not-found.tsx` offers Back to Tools. `mcp/[serverId]` owns MCP detail. Feature modules own controls and mutations.

## Dependencies

Uses `features/tools`, `features/orgs`, shared service failure UI and typed public core URL configuration. Called by workspace navigation and App links.

## Run & test

`bun run test -- 'app/(workspace)/tools' features/tools`; `bun run e2e -- tools.spec.ts` with mock core.
