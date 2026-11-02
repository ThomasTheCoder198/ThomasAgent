import type { AppSummary } from "@/lib/core/types";
import type { MCPServer } from "@/features/tools/mcp/types";
import { appPage, mcpPage } from "@/features/tools/contract";

/** A source row in the editor; transport DTOs stay at the mapping boundary. */
export type AgentSource = Pick<AppSummary, "sourceId" | "toolCount" | "name"> & {
  line: "app" | "mcp";
  href: string;
  disabled?: boolean;
  status?: MCPServer["status"];
};

export function agentSources(apps: AppSummary[], servers: MCPServer[]): AgentSource[] {
  return [
    ...apps.map((app) => ({ ...app, line: "app" as const, href: appPage(app.id) })),
    ...servers.map((server) => ({
      ...server,
      line: "mcp" as const,
      href: mcpPage(server.id),
      disabled: server.status === "unreachable" || server.status === "auth_required",
    })),
  ];
}
