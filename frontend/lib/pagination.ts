/** Cursor paging, shared by every list in the UI (core and ragx list endpoints return `meta.page {cursor, limit}`). */

/** Rows per fetch for each list; the tools lists page client-side over arrays core sends inline. */
export const PAGE_SIZE = {
  orgSwitcher: 5,
  recents: 20,
  models: 20,
  agents: 20,
  knowledgeBases: 20,
  tools: 5,
  members: 20,
} as const;

/** Debounce for a list's server-side `q` search, so typing does not fire one request per key. */
export const LIST_SEARCH_DEBOUNCE_MS = 250;
/** The sentinel counts as visible this far before it enters the scroll area, so the next page loads before the end. */
export const LIST_LOAD_MARGIN_PX = 96;
/** Skeleton rows shown while the first page and the next page load. */
export const LIST_SKELETON_ROWS = { first: 5, more: 2 } as const;

/** `meta.page`: `cursor` is the cursor of the NEXT page, null on the last. */
export type PageMeta = { cursor: string | null; limit: number };
export type PageResult<T> = { data: T[]; page: PageMeta };
/** What a list answer without `meta.page` means: there is no further page. */
export const NO_NEXT_PAGE: PageMeta = { cursor: null, limit: 0 };

/** One page fetch. `q` is the debounced search text; `signal` aborts a request a newer query made stale. */
export type FetchPage<T> = (
  cursor: string | null,
  limit: number,
  q: string,
  signal: AbortSignal,
) => Promise<PageResult<T>>;

/** `?limit=&cursor=&q=` for a list path; empty values are left out. */
export function pageQuery(limit: number, cursor: string | null, q = ""): string {
  const params = new URLSearchParams({ limit: String(limit) });
  if (cursor) params.set("cursor", cursor);
  const text = q.trim();
  if (text) params.set("q", text);
  return params.toString();
}

/** Compatibility bridge for detail screens while their collections gain independent UI pagers. */
export async function collectCursorPages<T>(
  load: (cursor: string | null) => Promise<PageResult<T>>,
): Promise<T[]> {
  const items: T[] = [];
  const seen = new Set<string>();
  let cursor: string | null = null;
  do {
    const result = await load(cursor);
    items.push(...result.data);
    cursor = result.page.cursor;
    if (cursor && seen.has(cursor)) throw new Error("Repeated pagination cursor");
    if (cursor) seen.add(cursor);
  } while (cursor);
  return items;
}
export function cursorPath(path: string, cursor: string | null, limit?: number): string {
  const query =
    limit === undefined ? new URLSearchParams(cursor ? { cursor } : {}).toString() : pageQuery(limit, cursor);
  return query ? `${path}${path.includes("?") ? "&" : "?"}${query}` : path;
}
