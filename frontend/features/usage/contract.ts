import { usageQuery, type UsageRange } from "./usage-range";

/** `GET /api/v1/usage?from=&to=&orgId=` (M4.1-5): a platform route, so the org is a filter, not part of the path. */
export const USAGE_PATH = "/api/v1/usage";

export const usagePath = (range: UsageRange, orgId: string | null) =>
  `${USAGE_PATH}?${usageQuery(range, orgId)}`;
