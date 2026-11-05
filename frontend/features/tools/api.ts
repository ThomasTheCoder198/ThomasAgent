import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import type {
  AppDetailMetadata,
  AppTool,
  UpdateToolRequest,
  UploadAppRequest,
  AgentToolSources,
  ToolCall,
} from "@/lib/core/types";
import { TOOLS_PATHS, type ToolCallQuery } from "./contract";
export async function uploadApp(
  orgId: string,
  input: UploadAppRequest,
  locale: Locale,
): Promise<AppDetailMetadata> {
  return apiFetch<AppDetailMetadata>(TOOLS_PATHS.apps(orgId), {
    method: "POST",
    body: JSON.stringify(input),
    locale,
  });
}
export async function activateVersion(
  orgId: string,
  appId: string,
  versionId: string,
  locale: Locale,
): Promise<AppDetailMetadata> {
  return apiFetch<AppDetailMetadata>(TOOLS_PATHS.activate(orgId, appId, versionId), {
    method: "POST",
    locale,
  });
}
export async function deleteApp(orgId: string, appId: string, locale: Locale): Promise<void> {
  await apiFetch(TOOLS_PATHS.app(orgId, appId), { method: "DELETE", locale });
}
export function updateTool(
  orgId: string,
  id: string,
  input: UpdateToolRequest,
  locale: Locale,
): Promise<AppTool> {
  return apiFetch(TOOLS_PATHS.tool(orgId, id), { method: "PATCH", body: JSON.stringify(input), locale });
}
export function setAgentSources(
  orgId: string,
  agentId: string,
  sourceIds: string[],
  locale: Locale,
): Promise<AgentToolSources> {
  return apiFetch(TOOLS_PATHS.agentSources(orgId, agentId), {
    method: "PUT",
    body: JSON.stringify({ sourceIds }),
    locale,
  });
}
export function listToolCalls(orgId: string, query: ToolCallQuery, locale: Locale) {
  return apiFetchPage<ToolCall[]>(TOOLS_PATHS.toolCalls(orgId, query), { locale });
}
