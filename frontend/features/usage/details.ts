import type { UsageSummary, UsageTotals } from "@/lib/core/types";
import { collectCursorPages, type PageResult } from "@/lib/pagination";

/**
 * Core pages each breakdown inside the same `/usage` response (totals are complete on every page), so the
 * charts get their full rows by following the cursor and concatenating each array.
 */
export async function collectUsage(
  load: (cursor: string | null) => Promise<{ data: UsageTotals; page: PageResult<unknown>["page"] }>,
): Promise<UsageSummary> {
  const pages = await collectCursorPages<UsageTotals>(async (cursor) => {
    const { data, page } = await load(cursor);
    return { data: [data], page };
  });
  return {
    ...(pages[0] as UsageTotals),
    byDay: pages.flatMap((totals) => totals.byDay ?? []),
    byModel: pages.flatMap((totals) => totals.byModel ?? []),
    byRole: pages.flatMap((totals) => totals.byRole ?? []),
    toolErrorRate: pages.flatMap((totals) => totals.toolErrorRate ?? []),
  };
}
