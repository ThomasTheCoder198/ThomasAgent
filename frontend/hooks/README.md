# hooks

## Purpose

Shared React hooks. Owns list loading (cursor and paged) and media queries; feature state stays in its feature.

## Entry points

- `useCursorList.ts` — infinite list over a cursor API (`meta.page`): one request in flight, dedupe by id, debounced `q` (250 ms) that restarts from page one and aborts the stale request, inline error with retry that keeps loaded rows, `sentinelRef` (IntersectionObserver on the nearest scroll container, `loadMarginPx`). Render states with `components/ListStates`.
- `usePagedList.ts` — page mode over a cursor stack for `components/Pager`; source `cursorSource` (API). A failed page keeps the one on screen.
- `useCopyWithToast.ts`, `useCopyWithCheck.ts` — clipboard copy that answers with a toast, or with a check on the button for a moment.
- `useDebouncedValue.ts` — `useDebouncedValue(value)`: the value after `LIST_SEARCH_DEBOUNCE_MS` of no change; list search boxes use it.
- `useRemote.ts` — `useRemote(load, key)`: loading / failed / ready for one read, reloaded when the key, the locale or a retry changes; a stale answer is dropped.
- `useMediaQuery.ts` — `useIsBelowMd`.
- `useElementWidth.ts` — `[ref, width]`: the element's rendered width, followed with a `ResizeObserver`; the charts size their SVG from it.
- `useWindowDrop.ts` — `useWindowDrop(onFiles, {enabled})`: true while a file is dragged over the window (Escape clears it); the drop is always swallowed so the browser never opens the file, and `enabled: false` (a chat run streaming) queues nothing. Window-level: only one owner may be mounted at a time — the KB page (`UploadDropZone`) and the chat composer are separate routes and never mount together.
- `intersection-stub.ts` — test helper that stubs IntersectionObserver.

Page sizes and constants live in `lib/pagination.ts` (`PAGE_SIZE`, `LIST_SEARCH_DEBOUNCE_MS`).

## Dependencies

- Uses: `lib/api/client`, `lib/pagination`.
- Used by: org switcher, sidebar recents, model combobox, Agents and Knowledge Base lists.

## Run & test

```bash
cd frontend
npx vitest run hooks components/Pager.test.tsx
```

## Common failures

- A list that loads everything at once: the scroll container is taller than the rows and `loadMarginPx` is large; use a bounded `max-h` or margin 0.

- `useHydrated.ts` returns false during server rendering and initial hydration, then true once React subscribes; secret-form submit buttons use it to keep native submission unavailable before handlers attach, and the widget preview before it portals into `document`.
