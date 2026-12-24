import "server-only";

import type { Page } from "@/lib/api/client";
import { serverFetchPage } from "@/lib/api/server";
import { pageQuery } from "@/lib/pagination";

import { REGISTRY_PATHS, type Model } from "./types";

/** Models per request while looking for some by id, and how many pages that may take (200 x 10). */
const RESOLVE_PAGE_LIMIT = 200;
const RESOLVE_MAX_PAGES = 10;

/**
 * Core has no GET /models/{id}, so a model outside the first page can only be found by paging: follows the cursor
 * until every id in `wanted` is loaded, or to the last page when `wanted` is omitted. `filter` is appended to the query.
 */
export async function loadModelsUntil(wanted?: Iterable<string>, filter = ""): Promise<Model[]> {
  const ids = wanted === undefined ? undefined : [...wanted];
  const models: Model[] = [];
  let cursor: string | null = null;
  for (let page = 0; page < RESOLVE_MAX_PAGES; page++) {
    const result: { data: Model[]; page: Page } = await serverFetchPage<Model[]>(
      `${REGISTRY_PATHS.models}?${pageQuery(RESOLVE_PAGE_LIMIT, cursor)}${filter}`,
    );
    models.push(...result.data);
    cursor = result.page.cursor;
    if (cursor === null || (ids !== undefined && ids.every((id) => models.some((m) => m.id === id)))) break;
  }
  return models;
}
