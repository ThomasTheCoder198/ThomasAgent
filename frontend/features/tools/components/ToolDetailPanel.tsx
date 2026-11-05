"use client";

import { useId } from "react";
import { useTranslations } from "next-intl";

import { Label } from "@/components/ui/Label";
import { Switch } from "@/components/ui/Switch";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { isToolMissing } from "../tool-state";

type Props = {
  id: string;
  tool: AppTool;
  disabled: boolean;
  save: (patch: UpdateToolRequest) => Promise<void>;
};

function PublicControl({ tool, disabled, save }: Omit<Props, "id">) {
  const t = useTranslations("tools"),
    id = useId();
  return (
    <div className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1">
      <Label htmlFor={id}>{t("public")}</Label>
      <Switch
        id={id}
        aria-label={t("public") + " · " + tool.modelName}
        checked={tool.public}
        disabled={disabled || !tool.manifestPublic}
        aria-describedby={id + "-hint"}
        onCheckedChange={(value) => void save({ public: value })}
      />
      <p id={id + "-hint"} className="text-muted-foreground text-sm">
        {t(tool.manifestPublic ? "widgetHint" : "publicHint")}
      </p>
    </div>
  );
}

function ToolFacts({ tool }: { tool: AppTool }) {
  const t = useTranslations("tools");
  const external = tool.source === "mcp" || tool.source === "composio";
  const facts = [
    [t("readOnly"), t(tool.readOnly ? "yes" : "no")],
    [t("idempotent"), t(tool.idempotent ? "yes" : "no")],
    ...(!external
      ? [
          [t("timeout"), tool.timeoutMs + " ms"],
          [t("failureMode"), tool.failureMode ? t(tool.failureMode) : t("unavailable")],
        ]
      : []),
  ];
  return (
    <dl className="text-muted-foreground flex flex-wrap gap-x-6 gap-y-1 text-sm">
      {facts.map(([label, fact]) => (
        <div key={label} className="flex gap-2">
          <dt>{label}</dt>
          <dd>{isToolMissing(tool) ? t("unavailable") : fact}</dd>
        </div>
      ))}
    </dl>
  );
}

/** What "Chi tiết" opens under a tool row: the full description, the widget switch and the read-only facts. */
export function ToolDetailPanel({ id, tool, disabled, save }: Props) {
  const external = tool.source === "mcp" || tool.source === "composio";
  return (
    <div id={id} className="bg-secondary mb-3 flex min-w-0 flex-col gap-2 rounded-sm p-3">
      {tool.description && <p className="text-sm break-words">{tool.description}</p>}
      {!external && <PublicControl tool={tool} disabled={disabled} save={save} />}
      <ToolFacts tool={tool} />
    </div>
  );
}
