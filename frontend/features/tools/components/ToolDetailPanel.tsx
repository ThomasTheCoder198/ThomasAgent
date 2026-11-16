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
    <dl className="flex flex-wrap gap-x-6 gap-y-1 text-sm">
      {facts.map(([label, fact]) => (
        <div key={label} className="flex gap-2">
          <dt className="text-muted-foreground">{label}</dt>
          <dd>{isToolMissing(tool) ? t("unavailable") : fact}</dd>
        </div>
      ))}
    </dl>
  );
}

/**
 * What the row's chevron opens, set under the row's text with no box of its own: the description exactly as the
 * model receives it (a long one scrolls inside a short window instead of pushing the list away), the widget switch
 * and the read-only facts.
 */
export function ToolDetailPanel({ id, tool, disabled, save }: Props) {
  const t = useTranslations("tools");
  const external = tool.source === "mcp" || tool.source === "composio";
  return (
    <div id={id} className="flex min-w-0 flex-col gap-3 pt-3 pb-1 md:pl-10">
      {tool.description && (
        <div className="min-w-0">
          <p className="text-muted-foreground text-xs font-medium">{t("modelDescription")}</p>
          <p
            // A scrolling region has to be reachable from the keyboard.
            tabIndex={0}
            className="scroll-quiet mt-1 max-h-40 max-w-prose overflow-y-auto pr-2 text-sm break-words whitespace-pre-line"
          >
            {tool.description.trim()}
          </p>
        </div>
      )}
      {!external && <PublicControl tool={tool} disabled={disabled} save={save} />}
      <ToolFacts tool={tool} />
    </div>
  );
}
