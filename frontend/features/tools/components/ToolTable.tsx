import type { AppTool } from "@/lib/core/types";
import { ToolRow } from "./ToolRow";
export function ToolTable({ orgId, tools }: { orgId: string; tools: AppTool[] }) {
  return (
    <ul className="divide-border divide-y">
      {tools.map((tool) => (
        <ToolRow key={`${tool.id}-${tool.policy}-${tool.public}`} orgId={orgId} tool={tool} />
      ))}
    </ul>
  );
}
