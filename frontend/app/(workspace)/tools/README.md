# Tools routes

## Purpose

Server-rendered selected-org Custom Apps list and detail. Loading skeletons mirror each route; missing Apps and recoverable core failures remain distinct.

## Entry points

`page.tsx` loads the org's Apps. `[appId]/page.tsx` awaits dynamic params and loads detail, keys and calls. `[appId]/not-found.tsx` offers Back to Tools. Feature modules own controls and mutations.

## Dependencies

Uses `features/tools`, `features/orgs`, shared service failure UI and typed public core URL configuration. Called by workspace navigation and App links.

## Run & test

`bun run test -- 'app/(workspace)/tools' features/tools`; `bun run e2e -- tools.spec.ts` with mock core.
