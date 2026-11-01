import type { AppTool } from "@/lib/core/types";
export function isToolMissing(tool: AppTool): boolean {
  return tool.source === "mcp" || tool.source === "composio" ? tool.missing === true : !tool.inActiveVersion;
}
