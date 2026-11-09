import type { AppSummary } from "@/lib/core/types";
import type { MCPServer } from "@/features/tools/mcp/types";
import { appPage, mcpPage } from "@/features/tools/contract";
import type { ComposioSettings } from "@/features/tools/composio/types";

/** A source row in the editor; transport DTOs stay at the mapping boundary. */
export type AgentSource = Pick<AppSummary, "sourceId" | "toolCount" | "name"> & {
  line: "app" | "mcp" | "cmp";
  href: string;
  disabled?: boolean;
  status?: MCPServer["status"] | ComposioSettings["status"];
};

export function agentSources(
  apps: AppSummary[],
  servers: MCPServer[],
  composio: ComposioSettings,
): AgentSource[] {
  return [
    ...apps.map((app) => ({ ...app, line: "app" as const, href: appPage(app.id) })),
    ...servers.map((server) => ({
      ...server,
      line: "mcp" as const,
      href: mcpPage(server.id),
      disabled: server.status === "unreachable" || server.status === "auth_required",
    })),
    ...(composio.sourceId
      ? [
          {
            sourceId: composio.sourceId,
            name: "Composio",
            line: "cmp" as const,
            href: "/tools",
            disabled: composio.status !== "ok",
            status: composio.status,
            toolCount: (composio.tools ?? []).filter(
              (tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing,
            ).length,
          },
        ]
      : []),
  ];
}

/** The meter turns to a warning from this share of the cap, before a save would be refused. */
export const TOOLS_NEAR_CAP_RATIO = 0.8;

export type BudgetLevel = "ok" | "near" | "over";

export function budgetLevel(count: number, max: number): BudgetLevel {
  if (count > max) return "over";
  return count >= max * TOOLS_NEAR_CAP_RATIO ? "near" : "ok";
}
