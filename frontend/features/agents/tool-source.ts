import type { AppSummary, AppTool } from "@/lib/core/types";
import type { MCPServer } from "@/features/tools/mcp/types";
import { appPage, mcpPage, TOOLS_TAB_PARAM, type ToolsTab } from "@/features/tools/contract";
import type { ComposioSettings } from "@/features/tools/composio/types";
import type { SourceOption } from "./source-options";

export type SourceLine = "app" | "mcp" | "cmp";

export function sourceOptionRow(row: SourceOption): AgentSource {
  const line = row.kind === "composio" ? "cmp" : row.kind;
  return {
    sourceId: row.sourceId,
    name: row.name,
    slug: row.slug,
    toolCount: row.toolCount,
    reviewCount: row.reviewCount,
    line,
    status: row.status,
    inactive: row.kind === "app" && row.hasActiveVersion === false,
    disabled:
      row.kind === "composio"
        ? row.status !== "ok"
        : row.status === "unreachable" || row.status === "auth_required",
    href:
      row.kind === "app" ? appPage(row.id) : row.kind === "mcp" ? mcpPage(row.id) : toolsTabHref("composio"),
  };
}

/** A source row in the editor; transport DTOs stay at the mapping boundary. */
export type AgentSource = Pick<AppSummary, "sourceId" | "toolCount" | "name"> & {
  line: SourceLine;
  href: string;
  /** Machine name the model sees in tool names; searched with the name. Composio has none. */
  slug?: string;
  disabled?: boolean;
  status?: MCPServer["status"] | ComposioSettings["status"];
  /** Changed definitions waiting for the operator; they stay out of `toolCount` until reviewed. */
  reviewCount?: number;
  /** An App without an active version offers nothing. */
  inactive?: boolean;
};

/** Where each source type is managed and added: the Tools page, on that source's tab. */
export const toolsTabHref = (tab: ToolsTab) => `/tools?${TOOLS_TAB_PARAM}=${tab}`;
export const SOURCE_TAB: Record<SourceLine, ToolsTab> = { app: "apps", mcp: "mcp", cmp: "composio" };

type Reviewable = Pick<AppTool, "policy" | "needsReview" | "missing">;

/** What an Agent would really get from a source: not off, not waiting for review, still offered by the source. */
export const eligibleTools = (tools: readonly Reviewable[]) =>
  tools.filter((tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing).length;
const reviewTools = (tools: readonly Reviewable[]) =>
  tools.filter((tool) => tool.needsReview && !tool.missing).length;

export const appSources = (apps: AppSummary[]): AgentSource[] =>
  apps.map((app) => ({
    sourceId: app.sourceId,
    name: app.name,
    slug: app.slug,
    toolCount: app.toolCount,
    line: "app",
    href: appPage(app.id),
    inactive: !app.activeVersion,
  }));

export const mcpSources = (servers: MCPServer[]): AgentSource[] =>
  servers.map((server) => ({
    sourceId: server.sourceId,
    name: server.name,
    slug: server.slug,
    // The page loader already counts eligible tools from the server's definitions.
    toolCount: server.toolCount,
    line: "mcp",
    href: mcpPage(server.id),
    status: server.status,
    disabled: server.status === "unreachable" || server.status === "auth_required",
    reviewCount: reviewTools(server.tools ?? []),
  }));

export const composioSources = (composio: ComposioSettings): AgentSource[] =>
  composio.sourceId
    ? [
        {
          sourceId: composio.sourceId,
          name: "Composio",
          line: "cmp",
          href: toolsTabHref("composio"),
          disabled: composio.status !== "ok",
          status: composio.status,
          toolCount: eligibleTools(composio.tools ?? []),
          reviewCount: reviewTools(composio.tools ?? []),
        },
      ]
    : [];

/** A status worth a line of text: anything but a healthy check. */
export const sourceProblem = (source: AgentSource) =>
  source.status && source.status !== "ok" ? source.status : undefined;

/** The operator should look at it: locked, unhealthy, unchecked, waiting for review or offering nothing. */
export const needsAttention = (source: AgentSource) =>
  Boolean(source.disabled || sourceProblem(source) || (source.reviewCount ?? 0) > 0 || source.inactive);

/** The meter turns to a warning from this share of the cap, before a save would be refused. */
export const TOOLS_NEAR_CAP_RATIO = 0.8;

export type BudgetLevel = "ok" | "near" | "over";

export function budgetLevel(count: number, max: number): BudgetLevel {
  if (count > max) return "over";
  return count >= max * TOOLS_NEAR_CAP_RATIO ? "near" : "ok";
}
