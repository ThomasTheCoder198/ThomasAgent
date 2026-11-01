"use client";
import { useTranslations } from "next-intl";
import type { MCPServer } from "./types";
const statusColour: Record<MCPServer["status"], string> = {
  ok: "bg-success",
  unreachable: "bg-destructive",
  auth_required: "bg-warning",
  unknown: "bg-muted-foreground",
  error: "bg-destructive",
};
export function McpStatus({ status }: { status: MCPServer["status"] }) {
  const t = useTranslations("mcp");
  return (
    <span className="inline-flex items-center gap-2 text-sm">
      <span aria-hidden="true" className={`size-2 shrink-0 rounded-full ${statusColour[status]}`} />
      {t(`status.${status}`)}
    </span>
  );
}
