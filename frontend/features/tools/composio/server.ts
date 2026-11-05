import "server-only";
import { serverFetch, serverFetchAll, type Loaded } from "@/lib/api/server";
import { ApiError } from "@/lib/api/client";
import type { AppTool } from "@/lib/core/types";
import { TOOLS_PATHS } from "../contract";
import type { ComposioSettings } from "./types";
export async function getComposio(orgId: string): Promise<Loaded<ComposioSettings>> {
  try {
    const path = TOOLS_PATHS.composio(orgId);
    const [metadata, tools] = await Promise.all([
      serverFetch<ComposioSettings>(path),
      serverFetchAll<AppTool>(`${path}/tools`),
    ]);
    return { ok: true, data: { ...metadata, tools } };
  } catch (error) {
    if (error instanceof ApiError) return { ok: false, message: error.message, requestId: error.requestId };
    throw error;
  }
}

/** The org's Composio record without its meta tools (a paged sub-resource the Tools tab loads itself). */
export async function getComposioStatus(orgId: string): Promise<Loaded<ComposioSettings>> {
  try {
    return { ok: true, data: await serverFetch<ComposioSettings>(TOOLS_PATHS.composio(orgId)) };
  } catch (error) {
    if (error instanceof ApiError) return { ok: false, message: error.message, requestId: error.requestId };
    throw error;
  }
}
