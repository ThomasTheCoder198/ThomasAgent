import { collectUsage } from "./details";
import type { Locale } from "@/i18n/config";
import { apiFetchPage } from "@/lib/api/client";
import type { UsageTotals } from "@/lib/core/types";
import { cursorPath } from "@/lib/pagination";

import { usagePath } from "./contract";
import type { UsageRange } from "./usage-range";

/** Cost, tokens and tool errors for a half-open UTC range, optionally for one org. */
export const getUsage = (range: UsageRange, orgId: string | null, locale: Locale) => {
  const path = usagePath(range, orgId);
  return collectUsage((cursor) => apiFetchPage<UsageTotals>(cursorPath(path, cursor), { locale }));
};
