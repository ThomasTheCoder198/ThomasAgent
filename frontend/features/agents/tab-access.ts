import { canAccess, type Access } from "@/lib/permissions/access";
import type { PermissionCode } from "@/lib/permissions/catalog.gen";

import { agentTabs, type AgentTab } from "./tab-ids";

/** The code that reads what a tab lists; Overview and Instructions are the agent itself (`agents.read`). */
const TAB_READ: Partial<Record<AgentTab, PermissionCode>> = {
  knowledge: "knowledge_bases.read",
  tools: "tools.read",
  widget: "widget.read",
  mcp: "mcp_keys.read",
};

/** Models is the admin's: only the admin chooses models (D11). A member never sees the tab. */
export function canSeeAgentTab(access: Access, tab: AgentTab): boolean {
  if (tab === "models") return access.isPlatformAdmin;
  const code = TAB_READ[tab];
  return code === undefined || canAccess(access, code);
}

export const visibleAgentTabs = (access: Access): AgentTab[] =>
  agentTabs.filter((tab) => canSeeAgentTab(access, tab));

/** A tab in the URL the caller may not see falls back to Overview. */
export const initialAgentTab = (access: Access, tab: AgentTab | undefined): AgentTab =>
  tab && canSeeAgentTab(access, tab) ? tab : "overview";
