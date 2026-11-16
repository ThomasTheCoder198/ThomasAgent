# Tools components

## Purpose

Compose the Tools index/detail with existing workspace and shadcn primitives, following `.impeccable/surfaces/tools.md`.

## Entry points

`SourceTabs` is the index tab bar (`?tab=`); `AppList` and `SourceRow` draw the ruled rows; `AppDetail` is the header plus tabs; `PagedList` is the shared page-of-five list with Pager and a failure/retry row (rows divided by soft `divider` hairlines only, no outer ink rule; 2026-11-12); `ToolList`/`ToolRow` show a tool (a chevron, the name over a one-line description, optional readable title via `presentation`; the chevron opens `ToolDetailPanel` with the full text, widget switch and facts) with a `ToggleGroup` policy (radiogroup `Chính sách · {tool}`; a tap on the selected item is ignored); `VersionList` activates immutable versions; `ToolCallList` pages metadata-only calls; dialogs own manifest/delete mutations; `ConnectionFacts` copies public data. `AppListSkeleton` mirrors route content.

## Dependencies

Tool detail toggles keep 44px mobile targets.

Paged list errors retain the current rows, expose the API request ID when supplied, and retry the failed cursor.

Uses the parent feature API, generated DTO aliases, next-intl, shared notifications, and Radix controls. Server routes pass loaded state; client components refresh after successful writes.

## Run & test

`bun run test -- features/tools/components`; `bun run e2e -- tools.spec.ts` exercises desktop/mobile upload, paging of tools/Apps/calls, one-tap policy, the detail panel, activation, delete and screenshots. Names and descriptions truncate with `title`; the full text is in the panel.

`DetailHeader` uses the shared shell Breadcrumb: Tools then the source tab, both navigable. Source rows keep count/status without a repeated Open action.
