import "server-only";

import { ApiError } from "@/lib/api/client";
import { serverFetch } from "@/lib/api/server";
import type { UsageSummary } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { usagePath } from "./contract";
import type { UsageRange } from "./usage-range";

/**
 * A failed read is a value the page renders as an error, never an empty chart that would read as "$0".
 * `refused` marks core's VALIDATION_FAILED (a range it will not serve): trying the same address again cannot help,
 * so the page offers the presets instead of Retry.
 */
export type UsageLoad =
  { ok: true; data: UsageSummary } | { ok: false; message: string; requestId?: string; refused: boolean };

export async function loadUsage(range: UsageRange, orgId: string | null): Promise<UsageLoad> {
  try {
    return { ok: true, data: await serverFetch<UsageSummary>(usagePath(range, orgId)) };
  } catch (err) {
    if (err instanceof ApiError) {
      return {
        ok: false,
        message: err.message,
        requestId: err.requestId,
        refused: err.code === ErrorCode.VALIDATION_FAILED,
      };
    }
    throw err;
  }
}
