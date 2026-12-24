import { PAGE_SIZE } from "@/lib/pagination";

export const MANIFEST_MAX_BYTES = 262144;
export const TOOL_POLICIES = ["auto", "ask", "off"] as const;
export const APP_CONTRACT_URL = "/app-contract.md";
/** Field and code core reports when the enabled Apps would push an Agent past its tool cap. */
export const SOURCE_IDS_FIELD = "sourceIds";
export const TOO_MANY_TOOLS_CODE = "TOO_MANY_TOOLS";
const org = (id: string) => `/api/v1/orgs/${encodeURIComponent(id)}`;
const app = (orgId: string, id: string) => `${org(orgId)}/apps/${encodeURIComponent(id)}`;
const mcpServer = (orgId: string, id: string) => `${org(orgId)}/mcp-servers/${encodeURIComponent(id)}`;
export type ToolCallQuery = { appId?: string; cursor?: string; limit?: number };
export const TOOLS_PATHS = {
  composio: (orgId: string) => `${org(orgId)}/composio`,
  composioToolkits: (orgId: string) => `${org(orgId)}/composio/toolkits`,
  composioToolkit: (orgId: string, slug: string) =>
    `${org(orgId)}/composio/toolkits/${encodeURIComponent(slug)}`,
  mcpServers: (orgId: string) => `${org(orgId)}/mcp-servers`,
  mcpServer,
  mcpTest: (orgId: string, id: string) => `${mcpServer(orgId, id)}/test`,
  mcpRefresh: (orgId: string, id: string) => `${mcpServer(orgId, id)}/refresh`,
  mcpSecret: (orgId: string, id: string) => `${mcpServer(orgId, id)}/secret`,
  mcpOAuth: (orgId: string, id: string) => `${mcpServer(orgId, id)}/oauth/start`,
  apps: (id: string) => `${org(id)}/apps`,
  app,
  activate: (orgId: string, appId: string, versionId: string) =>
    `${app(orgId, appId)}/versions/${encodeURIComponent(versionId)}/activate`,
  tool: (orgId: string, id: string) => `${org(orgId)}/tools/${encodeURIComponent(id)}`,
  toolCalls: (orgId: string, query: ToolCallQuery = {}) => {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries(query)) if (value !== undefined) params.set(key, String(value));
    return `${org(orgId)}/tool-calls${params.size ? `?${params}` : ""}`;
  },
  agentSources: (orgId: string, id: string) => `${org(orgId)}/agents/${encodeURIComponent(id)}/tool-sources`,
  signingKeys: "/api/v1/apps/signing-keys",
};

/** Rows per page of every Tools list (Apps, servers, accounts, tools, versions, calls). */
export const TOOLS_PAGE_SIZE = PAGE_SIZE.tools;
/** The index tabs, in display order; `?tab=` carries one and anything else falls back to the first. */
export const TOOLS_TABS = ["apps", "mcp", "composio"] as const;
export type ToolsTab = (typeof TOOLS_TABS)[number];
export const TOOLS_TAB_PARAM = "tab";
export const toolsTabOf = (raw: string | undefined): ToolsTab =>
  TOOLS_TABS.find((tab) => tab === raw) ?? TOOLS_TABS[0];
export const TOOLS_ROUTE = "/tools";
export const appPage = (id: string) => `${TOOLS_ROUTE}/${encodeURIComponent(id)}`;
export const mcpPage = (id: string) => `${TOOLS_ROUTE}/mcp/${encodeURIComponent(id)}`;
/** Where each source type is managed and added: the index, on that source's tab. */
export const toolsTabHref = (tab: ToolsTab) => `${TOOLS_ROUTE}?${TOOLS_TAB_PARAM}=${tab}`;
/** Tabs of an App detail page and of an MCP server detail page. */
export const APP_DETAIL_TABS = ["tools", "versions", "connection", "calls"] as const;
export const MCP_DETAIL_TABS = ["tools", "connection"] as const;
