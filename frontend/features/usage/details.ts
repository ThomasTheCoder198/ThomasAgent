import type { UsageSummary, UsageTotals } from "@/lib/core/types";
import type { PageResult } from "@/lib/pagination";

type Rows = Pick<UsageSummary, "byDay" | "byModel" | "byRole" | "toolErrorRate">;

/**
 * Core pages each breakdown inside the same `/usage` response (totals are complete on every page), so the
 * charts get their full rows by following the cursor and concatenating each array.
 */
export async function collectUsage(
  load: (cursor: string | null) => Promise<{ data: UsageTotals; page: PageResult<unknown>["page"] }>,
): Promise<UsageSummary> {
  const rows: Rows = { byDay: [], byModel: [], byRole: [], toolErrorRate: [] };
  const seen = new Set<string>();
  let totals: UsageTotals | null = null;
  let cursor: string | null = null;
  do {
    const result = await load(cursor);
    totals ??= result.data;
    rows.byDay.push(...(result.data.byDay ?? []));
    rows.byModel.push(...(result.data.byModel ?? []));
    rows.byRole.push(...(result.data.byRole ?? []));
    rows.toolErrorRate.push(...(result.data.toolErrorRate ?? []));
    cursor = result.page.cursor;
    if (cursor && seen.has(cursor)) throw new Error("Repeated pagination cursor");
    if (cursor) seen.add(cursor);
  } while (cursor);
  return { ...(totals as UsageTotals), ...rows };
}
