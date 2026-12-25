import "server-only";

import { RAGX_PATHS } from "@/features/knowledge-bases/contract";
import { loadNamedModels } from "@/features/registry/server";
import type { Model } from "@/features/registry/types";
import { ORG_ROLE_PATHS } from "@/features/settings/contract";
import { getAgentSources } from "@/features/tools/server";
import { getAgentWidget } from "@/features/widget/server";
import { ApiError } from "@/lib/api/client";
import { serverFetchOptional, serverFetchPage, serverFetchResult, type Loaded } from "@/lib/api/server";
import { PAGE_SIZE, pageQuery } from "@/lib/pagination";
import { canAccess, type Access } from "@/lib/permissions/access";
import type { Agent, OrgModelRole, AgentToolSources, Widget } from "@/lib/core/types";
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

export type AgentPageData = {
  orgId: string;
  agent: Agent;
  knowledgeBases: Loaded<KnowledgeBase[]>;
  models: Loaded<Model[]>;
  roles: Loaded<OrgModelRole[]>;
  toolSources: Loaded<AgentToolSources>;
  /** `data: null` is an Agent without a widget. */
  widget: Loaded<Widget | null>;
};

const notLoaded = <T>(data: T): Loaded<T> => ({ ok: true, data });

/** The model ids this page has to name: each role's default for the org and the Agent's own overrides. */
function namedModelIds(agent: Agent, roles: Loaded<OrgModelRole[]>): string[] {
  const overrides = Object.values((agent.modelOverrides ?? {}) as Record<string, string | undefined>);
  const inherited = roles.ok ? roles.data.map((r) => r.effectiveModelId) : [];
  return [...inherited, ...overrides].filter((id): id is string => Boolean(id));
}

/**
 * Supporting lists never silently become empty: a failure is carried to the tab that needs it. A list the caller
 * may not read is not requested at all (core would answer FORBIDDEN): the models and roles are platform data, and
 * only the admin chooses models (D11); the KB list, tool sources and widget follow their own read codes. The tabs
 * that would show a skipped list are hidden (see `visibleAgentTabs`), so `notLoaded` is never rendered as data.
 */
export async function getAgentPage(orgId: string, id: string, access: Access): Promise<AgentPageData | null> {
  const admin = access.isPlatformAdmin;
  const [agent, knowledgeBases, roles, toolSources, widget] = await Promise.all([
    serverFetchOptional<Agent | null>(AGENT_PATHS.agent(orgId, id), null),
    canAccess(access, "knowledge_bases.read")
      ? serverFetchResult<KnowledgeBase[]>(RAGX_PATHS.knowledgeBases(orgId))
      : notLoaded<KnowledgeBase[]>([]),
    admin ? serverFetchResult<OrgModelRole[]>(ORG_ROLE_PATHS.roles(orgId)) : notLoaded<OrgModelRole[]>([]),
    canAccess(access, "tools.read")
      ? getAgentSources(orgId, id)
      : notLoaded<AgentToolSources>({ sourceIds: [], toolCount: 0, maxTools: 0 }),
    canAccess(access, "widget.read") ? getAgentWidget(orgId, id) : notLoaded<Widget | null>(null),
  ]);
  if (!agent) return null;
  // After the rest: which models to page for is only known once the Agent and the roles are read.
  const models = admin ? await loadNamedModels(namedModelIds(agent, roles)) : notLoaded<Model[]>([]);
  return { orgId, agent, knowledgeBases, models, roles, toolSources, widget };
}
