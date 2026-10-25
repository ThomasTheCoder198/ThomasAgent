import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { UsageSummary } from "@/lib/core/types";

import { usagePath } from "./contract";
import type { UsageRange } from "./usage-range";

/** Cost, tokens and tool errors for a half-open UTC range, optionally for one org. */
export const getUsage = (range: UsageRange, orgId: string | null, locale: Locale) =>
  apiFetch<UsageSummary>(usagePath(range, orgId), { locale });
