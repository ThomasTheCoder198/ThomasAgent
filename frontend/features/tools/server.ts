import { collectCursorPages, cursorPath } from "@/lib/pagination";
import type { AgentToolSources } from "@/lib/core/types";
import "server-only";
import { notFound } from "next/navigation";
import { ApiError } from "@/lib/api/client";
import { serverFetch, serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import type { AppSummary, AppDetailMetadata, SigningKeys } from "@/lib/core/types";
import type { Access } from "@/lib/permissions/access";
import { TOOLS_PATHS } from "./contract";
const HTTP_NOT_FOUND = 404;
export const listApps = (orgId: string): Promise<Loaded<AppSummary[]>> =>
  serverFetchResult(TOOLS_PATHS.apps(orgId));
/** The signing keys are platform data (`GET /apps/signing-keys` is admin-only): a member's page does not ask for them. */
export async function getAppPage(orgId: string, appId: string, access: Access) {
  let detail: AppDetailMetadata;
  try {
    detail = await serverFetch<AppDetailMetadata>(TOOLS_PATHS.app(orgId, appId));
  } catch (error) {
    if (error instanceof ApiError && error.status === HTTP_NOT_FOUND && error.code === "APP_NOT_FOUND")
      notFound();
    if (error instanceof ApiError)
      return { ok: false as const, message: error.message, requestId: error.requestId };
    throw error;
  }
  const keys = access.isPlatformAdmin ? await serverFetchResult<SigningKeys>(TOOLS_PATHS.signingKeys) : null;
  return { ok: true as const, data: { detail, keys } };
}

export async function getAgentSources(orgId: string, agentId: string): Promise<Loaded<AgentToolSources>> {
  try {
    const path = TOOLS_PATHS.agentSources(orgId, agentId);
    const first = await serverFetchPage<AgentToolSources>(path);
    const sourceIds = await collectCursorPages<string>(async (cursor) => {
      const result = cursor ? await serverFetchPage<AgentToolSources>(cursorPath(path, cursor)) : first;
      return { data: result.data.sourceIds, page: result.page };
    });
    return { ok: true, data: { ...first.data, sourceIds } };
  } catch (error) {
    if (error instanceof ApiError) return { ok: false, message: error.message, requestId: error.requestId };
    throw error;
  }
}
