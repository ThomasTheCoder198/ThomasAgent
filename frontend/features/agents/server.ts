import "server-only";

import { RAGX_PATHS } from "@/features/knowledge-bases/contract";
import { REGISTRY_PATHS, type Model } from "@/features/registry/types";
import { ORG_ROLE_PATHS } from "@/features/settings/contract";
import { listApps } from "@/features/tools/server";
import { listMcpServers } from "@/features/tools/mcp/server";
import type { MCPServer } from "@/features/tools/mcp/types";
import type { ComposioSettings } from "@/features/tools/composio/types";
import { TOOLS_PATHS } from "@/features/tools/contract";
import { getAgentWidget } from "@/features/widget/server";
import { serverFetchOptional, serverFetchResult, type Loaded } from "@/lib/api/server";
import type { Agent, OrgModelRole, AppSummary, AgentToolSources, Widget } from "@/lib/core/types";
import type { KnowledgeBase } from "@/lib/ragx/types";

import { AGENT_PATHS } from "./contract";

export function listAgents(orgId: string): Promise<Loaded<Agent[]>> {
  return serverFetchResult<Agent[]>(AGENT_PATHS.agents(orgId));
}

/** List summaries count discoveries; the enablement preview needs policies and review/missing flags. */
async function listAgentMcpServers(orgId: string): Promise<Loaded<MCPServer[]>> {
  const listed = await listMcpServers(orgId);
  if (!listed.ok) return listed;
  const details = await Promise.all(
    listed.data.map((server) => serverFetchResult<MCPServer>(TOOLS_PATHS.mcpServer(orgId, server.id))),
  );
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
      serverFetchResult<AgentToolSources>(TOOLS_PATHS.agentSources(orgId, id)),
      listAgentMcpServers(orgId),
      serverFetchResult<ComposioSettings>(TOOLS_PATHS.composio(orgId)),
      getAgentWidget(orgId, id),
    ]);
  return agent
    ? { orgId, agent, knowledgeBases, models, roles, apps, toolSources, mcpServers, composio, widget }
    : null;
}
