import type { Locale } from "@/i18n/config";
import { apiFetchPage } from "@/lib/api/client";
import type { AppSummary, AppTool, AppVersion, ToolCall } from "@/lib/core/types";
import { pageQuery, type FetchPage } from "@/lib/pagination";
import { cursorSource } from "@/hooks/usePagedList";
import { TOOLS_PATHS, TOOLS_PAGE_SIZE } from "./contract";
import { COMPOSIO_META_TOOLS_PAGE_SIZE } from "./composio/constants";
import type { ComposioToolkit } from "./composio/types";
import type { MCPServer } from "./mcp/types";

/** A list endpoint as a `FetchPage`: the Tools pages page the sub-resources straight from core, one page at a time. */
function pageFetcher<T>(path: string, locale: Locale, extra = ""): FetchPage<T> {
  return (cursor, limit, _q, signal) =>
    apiFetchPage<T[]>(`${path}${path.includes("?") ? "&" : "?"}${pageQuery(limit, cursor)}${extra}`, {
      locale,
      signal,
    });
}

export const appsSource = (orgId: string, locale: Locale) =>
  cursorSource<AppSummary>(pageFetcher(TOOLS_PATHS.apps(orgId), locale), TOOLS_PAGE_SIZE);
export const mcpServersSource = (orgId: string, locale: Locale) =>
  cursorSource<MCPServer>(pageFetcher(TOOLS_PATHS.mcpServers(orgId), locale), TOOLS_PAGE_SIZE);
export type ToolkitFilter = { category?: string; connected?: boolean };
/** The catalog as a `FetchPage`: search text is `q`; core pages it with Composio's own cursor. */
export function composioToolkitsFetcher(
  orgId: string,
  locale: Locale,
  { category, connected }: ToolkitFilter,
): FetchPage<ComposioToolkit> {
  const extra =
    (category ? `&category=${encodeURIComponent(category)}` : "") + (connected ? "&connected=true" : "");
  return (cursor, limit, q, signal) =>
    apiFetchPage<ComposioToolkit[]>(
      `${TOOLS_PATHS.composioToolkits(orgId)}?${pageQuery(limit, cursor, q)}${extra}`,
      {
        locale,
        signal,
      },
    );
}
export const composioToolsSource = (orgId: string, locale: Locale) =>
  cursorSource<AppTool>(
    pageFetcher(`${TOOLS_PATHS.composio(orgId)}/tools`, locale),
    COMPOSIO_META_TOOLS_PAGE_SIZE,
  );
export const appToolsSource = (orgId: string, appId: string, locale: Locale) =>
  cursorSource<AppTool>(pageFetcher(`${TOOLS_PATHS.app(orgId, appId)}/tools`, locale), TOOLS_PAGE_SIZE);
export const appVersionsSource = (orgId: string, appId: string, locale: Locale) =>
  cursorSource<AppVersion>(pageFetcher(`${TOOLS_PATHS.app(orgId, appId)}/versions`, locale), TOOLS_PAGE_SIZE);
export const mcpToolsSource = (orgId: string, serverId: string, locale: Locale) =>
  cursorSource<AppTool>(
    pageFetcher(`${TOOLS_PATHS.mcpServer(orgId, serverId)}/tools`, locale),
    TOOLS_PAGE_SIZE,
  );
export const toolCallsSource = (orgId: string, appId: string, locale: Locale) =>
  cursorSource<ToolCall>(pageFetcher(TOOLS_PATHS.toolCalls(orgId, { appId }), locale), TOOLS_PAGE_SIZE);
