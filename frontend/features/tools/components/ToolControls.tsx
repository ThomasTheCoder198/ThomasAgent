"use client";
import { useId } from "react";
import { useTranslations } from "next-intl";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/Select";
import { Switch } from "@/components/ui/Switch";
import { Label } from "@/components/ui/Label";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { TOOL_POLICIES } from "../contract";
import { isToolMissing } from "../tool-state";
type Props = { tool: AppTool; disabled: boolean; save: (patch: UpdateToolRequest) => Promise<void> };
export function ToolControls({ tool, disabled, save }: Props) {
  const t = useTranslations("tools"),
    id = useId();
  const external = tool.source === "mcp" || tool.source === "composio";
  return (
    <div className="flex flex-wrap items-start gap-6">
      <div className="flex flex-col gap-2">
        <Label htmlFor={id}>{t("policy")}</Label>
        <Select
          value={tool.policy}
          disabled={disabled}
          onValueChange={(policy) => void save({ policy: policy as AppTool["policy"] })}
        >
          <SelectTrigger id={id} aria-label={t("policy") + " · " + tool.modelName} className="w-44">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {TOOL_POLICIES.map((policy) => (
              <SelectItem key={policy} value={policy}>
                {t("policies." + policy)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {!external && <PublicControl tool={tool} disabled={disabled} save={save} />}
    </div>
  );
}
function PublicControl({ tool, disabled, save }: Props) {
  const t = useTranslations("tools"),
    id = useId();
  return (
    <div className="flex min-h-11 min-w-0 flex-1 flex-col gap-2">
      <Label htmlFor={id} className="inline-flex min-h-11 items-center md:min-h-0">
        {t("public")}
      </Label>
      <div className="flex min-h-11 items-center">
        <Switch
          id={id}
          aria-label={t("public") + " · " + tool.modelName}
          checked={tool.public}
          disabled={disabled || !tool.manifestPublic}
          aria-describedby={id + "-hint"}
          onCheckedChange={(value) => void save({ public: value })}
        />
      </div>
      <p id={id + "-hint"} className="text-muted-foreground text-sm">
        {t(tool.manifestPublic ? "widgetHint" : "publicHint")}
      </p>
    </div>
  );
}
export function ToolFacts({ tool }: { tool: AppTool }) {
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
    <dl className="text-muted-foreground flex flex-wrap gap-x-6 gap-y-2 text-sm md:col-span-2">
      {facts.map(([label, fact]) => (
        <div key={label} className="flex gap-2">
          <dt>{label}</dt>
          <dd>{isToolMissing(tool) ? t("unavailable") : fact}</dd>
        </div>
      ))}
    </dl>
  );
}
