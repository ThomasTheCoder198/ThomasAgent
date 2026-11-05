# Tools components

## Purpose

Compose the Tools index/detail with existing workspace and shadcn primitives, following `.impeccable/surfaces/tools.md`.

## Entry points

`SourceTabs` is the index tab bar (`?tab=`); `AppList` and `SourceRow` draw the ruled rows; `AppDetail` is the header plus tabs; `PagedList` is the shared page-of-five list with Pager and a failure/retry row; `ToolList`/`ToolRow` show a tool (one-line description; "Chi tiết" opens `ToolDetailPanel` with the full text, widget switch and facts) with a `ToggleGroup` policy (radiogroup `Chính sách · {tool}`; a tap on the selected item is ignored); `VersionList` activates immutable versions; `ToolCallList` pages metadata-only calls; dialogs own manifest/delete mutations; `ConnectionFacts` copies public data. `AppListSkeleton` mirrors route content.

## Dependencies

`DetailHeader` keeps the small Back to Tools link immediately above the title on App and MCP details, with a 44px mobile target. Tool detail toggles also keep 44px mobile targets.

Paged list errors retain the current rows, expose the API request ID when supplied, and retry the failed cursor.

Uses the parent feature API, generated DTO aliases, next-intl, shared notifications, and Radix controls. Server routes pass loaded state; client components refresh after successful writes.

## Run & test

`bun run test -- features/tools/components`; `bun run e2e -- tools.spec.ts` exercises desktop/mobile upload, paging of tools/Apps/calls, one-tap policy, the detail panel, activation, delete and screenshots. Names and descriptions truncate with `title`; the full text is in the panel.
