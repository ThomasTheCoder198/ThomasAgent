import "server-only";
import { notFound } from "next/navigation";
import { ApiError } from "@/lib/api/client";
import { serverFetch, serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import type { AppSummary, AppDetail, SigningKeys, ToolCall } from "@/lib/core/types";
import { TOOLS_PATHS } from "./contract";
const HTTP_NOT_FOUND = 404;
export const listApps = (orgId: string): Promise<Loaded<AppSummary[]>> =>
  serverFetchResult(TOOLS_PATHS.apps(orgId));
async function calls(
  orgId: string,
  appId: string,
): Promise<Loaded<Awaited<ReturnType<typeof serverFetchPage<ToolCall[]>>>>> {
  try {
    return { ok: true, data: await serverFetchPage<ToolCall[]>(TOOLS_PATHS.toolCalls(orgId, { appId })) };
  } catch (error) {
    if (error instanceof ApiError) return { ok: false, message: error.message, requestId: error.requestId };
    throw error;
  }
}
export async function getAppPage(orgId: string, appId: string) {
  let detail: AppDetail;
  try {
    detail = await serverFetch<AppDetail>(TOOLS_PATHS.app(orgId, appId));
  } catch (error) {
    if (error instanceof ApiError && error.status === HTTP_NOT_FOUND && error.code === "APP_NOT_FOUND")
      notFound();
    if (error instanceof ApiError)
      return { ok: false as const, message: error.message, requestId: error.requestId };
    throw error;
  }
  const [keys, history] = await Promise.all([
    serverFetchResult<SigningKeys>(TOOLS_PATHS.signingKeys),
    calls(orgId, appId),
  ]);
  return { ok: true as const, data: { detail, keys, history } };
}
