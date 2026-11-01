"use client";
import { useTranslations } from "next-intl";
import { ToolRow } from "../components/ToolRow";
import { isToolMissing } from "../tool-state";
import type { MCPServer } from "./types";
export function McpToolList({ orgId, tools = [] }: { orgId: string; tools: MCPServer["tools"] }) {
  const t = useTranslations("mcp");
  const available = tools.filter((tool) => !isToolMissing(tool)),
    missing = tools.filter(isToolMissing);
  return (
    <section className="border-border border-t py-6">
      <h2 className="text-lg font-semibold">{t("tools")}</h2>
      <p className="text-muted-foreground mt-2 text-sm">{t("reviewHint")}</p>
      {!available.length && <p className="text-muted-foreground py-6">{t("noTools")}</p>}
      <ul className="divide-border divide-y">
        {available.map((tool) => (
          <ToolRow key={tool.id + tool.policy + tool.needsReview} orgId={orgId} tool={tool} />
        ))}
      </ul>
      {missing.length > 0 && (
        <details className="border-border border-t">
          <summary className="focus-visible:ring-ring min-h-11 cursor-pointer py-3 focus-visible:ring-2">
            {t("missing", { count: missing.length })}
          </summary>
          <ul className="divide-border divide-y">
            {missing.map((tool) => (
              <ToolRow key={tool.id} orgId={orgId} tool={tool} />
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}
