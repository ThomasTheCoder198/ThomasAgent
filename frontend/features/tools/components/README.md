# Tools components

## Purpose

Compose the Tools index/detail with existing workspace and shadcn primitives, following `.impeccable/surfaces/tools.md`.

## Entry points

`AppList` and `AppDetail` own layout; dialogs own manifest/delete mutations; `VersionList` activates immutable versions; `ToolRow` saves one policy/public change; `ConnectionFacts` copies public data; `ToolCallList` appends cursor pages and preserves rows on failure. `AppListSkeleton` mirrors route content.

## Dependencies

Uses the parent feature API, generated DTO aliases, next-intl, shared notifications, and Radix controls. Server routes pass loaded state; client components refresh after successful writes.

## Run & test

`bun run test -- features/tools/components`; `bun run e2e -- tools.spec.ts` exercises desktop/mobile upload, activation, policy, public restrictions, delete and screenshots. Long identifiers wrap; calls use a semantic list on mobile and a table from md.
