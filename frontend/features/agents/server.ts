import { getComposio } from "@/features/tools/composio/server";
import "server-only";

import { RAGX_PATHS } from "@/features/knowledge-bases/contract";
import { REGISTRY_PATHS, type Model } from "@/features/registry/types";
import { ORG_ROLE_PATHS } from "@/features/settings/contract";
import { listApps, getAgentSources } from "@/features/tools/server";
import { listMcpServers, getMcpServer } from "@/features/tools/mcp/server";
import type { MCPServer } from "@/features/tools/mcp/types";
import type { ComposioSettings } from "@/features/tools/composio/types";
import { getAgentWidget } from "@/features/widget/server";
import { ApiError } from "@/lib/api/client";
import { serverFetchOptional, serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import { PAGE_SIZE, pageQuery } from "@/lib/pagination";
import type { Agent, OrgModelRole, AppSummary, AgentToolSources, Widget } from "@/lib/core/types";
import type { KnowledgeBase } from "@/lib/ragx/types";

import { AGENT_PATHS } from "./contract";

export function listAgents(orgId: string): Promise<Loaded<Agent[]>> {
  return serverFetchResult<Agent[]>(AGENT_PATHS.agents(orgId));
}

/** The Agents list's first page (20) and the cursor of the rest, which the list loads as it scrolls. */
export async function listAgentsFirstPage(
  orgId: string,
): Promise<Loaded<{ agents: Agent[]; next: string | null }>> {
  try {
    const { data, page } = await serverFetchPage<Agent[]>(
      `${AGENT_PATHS.agents(orgId)}?${pageQuery(PAGE_SIZE.agents, null)}`,
    );
    return { ok: true, data: { agents: data, next: page.cursor } };
  } catch (err) {
    if (err instanceof ApiError) return { ok: false, message: err.message, requestId: err.requestId };
    throw err;
  }
}

/** List summaries count discoveries; the enablement preview needs policies and review/missing flags. */
async function listAgentMcpServers(orgId: string): Promise<Loaded<MCPServer[]>> {
  const listed = await listMcpServers(orgId);
  if (!listed.ok) return listed;
  const details = await Promise.all(listed.data.map((server) => getMcpServer(orgId, server.id)));
  const rows: MCPServer[] = [];
  for (const detail of details) {
    if (!detail.ok) return detail;
    const server = detail.data;
    rows.push({
      ...server,
      toolCount: (server.tools ?? []).filter(
        (tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing,
      ).length,
    });
  }
  return { ok: true, data: rows };
}

export type AgentPageData = {
  orgId: string;
  agent: Agent;
  knowledgeBases: Loaded<KnowledgeBase[]>;
  models: Loaded<Model[]>;
  roles: Loaded<OrgModelRole[]>;
  apps: Loaded<AppSummary[]>;
  mcpServers: Loaded<MCPServer[]>;
  composio: Loaded<ComposioSettings>;
  toolSources: Loaded<AgentToolSources>;
  /** `data: null` is an Agent without a widget. */
  widget: Loaded<Widget | null>;
};

/** Supporting lists never silently become empty: a failure is carried to the tab that needs it. */
export async function getAgentPage(orgId: string, id: string): Promise<AgentPageData | null> {
  const [agent, knowledgeBases, models, roles, apps, toolSources, mcpServers, composio, widget] =
    await Promise.all([
      serverFetchOptional<Agent | null>(AGENT_PATHS.agent(orgId, id), null),
      serverFetchResult<KnowledgeBase[]>(RAGX_PATHS.knowledgeBases(orgId)),
      serverFetchResult<Model[]>(REGISTRY_PATHS.models),
      serverFetchResult<OrgModelRole[]>(ORG_ROLE_PATHS.roles(orgId)),
      listApps(orgId),
      getAgentSources(orgId, id),
      listAgentMcpServers(orgId),
      getComposio(orgId),
      getAgentWidget(orgId, id),
    ]);
  return agent
    ? { orgId, agent, knowledgeBases, models, roles, apps, toolSources, mcpServers, composio, widget }
    : null;
}
