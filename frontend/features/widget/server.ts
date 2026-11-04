import "server-only";

import { ApiError } from "@/lib/api/client";
import { serverFetch, type Loaded } from "@/lib/api/server";
import type { Widget } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";

import { WIDGET_PATHS } from "./contract";

/** `data: null` is a healthy answer: this Agent has no widget yet. Any other failure is carried to the tab. */
export async function getAgentWidget(orgId: string, agentId: string): Promise<Loaded<Widget | null>> {
  try {
    return { ok: true, data: await serverFetch<Widget>(WIDGET_PATHS.widget(orgId, agentId)) };
  } catch (err) {
    if (!(err instanceof ApiError)) throw err;
    if (err.code === ErrorCode.WIDGET_NOT_FOUND) return { ok: true, data: null };
    return { ok: false, message: err.message, requestId: err.requestId };
  }
}
