# lib

## Purpose

Shared browser/server helpers for environment settings, formatting, notifications, contrast and runtime state.

## Entry points

- `cn.ts`: `cn`.
- `cookie.ts`: `ONE_YEAR_SECONDS`, the lifetime of the UI-memory cookies.
- `env.ts`: `env`.
- `format.ts`: `PERCENT`, `formatSeconds`, `formatTokens`, `formatCost`, `formatCostExact`, `formatScore`.
- `notify.ts`: `AUTO_DISMISS_MS`, `ERROR_DISMISS_MS`, `ErrorNotice`, `describeError`, `requestIdDetail`, `notifySuccess`.
- `pagination.ts`: `PAGE_SIZE`, `LIST_SEARCH_DEBOUNCE_MS`, `LIST_LOAD_MARGIN_PX`, `LIST_SKELETON_ROWS`, `PageMeta`, `PageResult`.
- `request-path.ts`: `PATHNAME_HEADER`, `pathFromHeaders`.
- `search-params.ts`: `singleParam`, the one value of a query parameter (a repeated one is treated as absent).
- `stagger.ts`: `staggerStyle`.
- `useNotify.ts`: `useNotify`.
- `storage/`: the presigned-POST storage leg shared by KB uploads and chat attachments (see its README).
- Additional support and regression files are colocated.

## Dependencies

- Uses: `@/features/auth/paths`, `@/i18n/config`, `@/lib/api/client`, `@/lib/errors/codes.gen`
- Composition and callers: [parent module](../README.md).

## Run & test

```bash
cd frontend
node node_modules/typescript/bin/tsc --noEmit -p .
bun run lint
bun run test -- lib
```

## Conventions

Core frontend design: `ifixai.ai-design.md`. Shared API shapes come from generated contracts; user-facing messages live in `messages/`.
