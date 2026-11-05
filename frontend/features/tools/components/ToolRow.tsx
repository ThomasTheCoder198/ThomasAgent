"use client";

import { useId, useState } from "react";
import { useLocale, useTranslations } from "next-intl";

import { lineText, toolLineOf } from "@/components/lines";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/ToggleGroup";
import type { Locale } from "@/i18n/config";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { updateTool } from "../api";
import { TOOL_POLICIES } from "../contract";
import { fieldErrors, fieldMessage } from "../format";
import { isToolMissing } from "../tool-state";
import { ToolDetailPanel } from "./ToolDetailPanel";

type Props = { orgId: string; tool: AppTool; update?: (patch: UpdateToolRequest) => Promise<AppTool> };

function useToolSave({ orgId, tool, update }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    notify = useNotify();
  const [value, setValue] = useState(tool),
    [pending, setPending] = useState(false),
    [fields, setFields] = useState<ReturnType<typeof fieldErrors>>([]);
  // Immediate save per control: show the new value now, restore the old one if core refuses it.
  async function save(patch: UpdateToolRequest) {
    if (pending) return;
    const previous = value;
    setValue({ ...value, ...patch });
    setPending(true);
    setFields([]);
    try {
      setValue(await (update ? update(patch) : updateTool(orgId, tool.id, patch, locale)));
      notify.success(t("saved"));
    } catch (error) {
      setValue(previous);
      setFields(fieldErrors(error));
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return { value, pending, fields, save };
}

type TitleProps = { tool: AppTool; expanded: boolean; panelId: string; onToggle: () => void };

function ToolTitle({ tool, expanded, panelId, onToggle }: TitleProps) {
  const t = useTranslations("tools");
  const line = toolLineOf(tool.source) ?? "app";
  const toggleLabel = t(expanded ? "collapse" : "details");
  return (
    <div className="min-w-0 flex-1">
      <div className="flex min-w-0 items-center gap-2">
        <h3 className={"truncate font-mono text-sm font-medium " + lineText[line]} title={tool.modelName}>
          {tool.modelName}
        </h3>
        {tool.public && <Badge variant="primary">{t("publicBadge")}</Badge>}
        {tool.needsReview && <Badge variant="warning">{t("needsReview")}</Badge>}
      </div>
      <div className="text-muted-foreground flex min-w-0 items-baseline gap-2 text-sm">
        <span className="truncate" title={tool.description}>
          {tool.description}
        </span>
        <Button
          variant="link"
          size="sm"
          className="h-auto shrink-0 p-0 max-md:min-h-11 max-md:min-w-11"
          aria-expanded={expanded}
          aria-controls={panelId}
          aria-label={toggleLabel + " · " + tool.modelName}
          onClick={onToggle}
        >
          {toggleLabel}
        </Button>
      </div>
    </div>
  );
}

/**
 * One tool: its name, a one-line description with a "Chi tiết" toggle, and the policy as a three-way group that saves
 * on click. Everything else (full text, widget switch, facts) lives in the panel the toggle opens.
 */
export function ToolRow(props: Props) {
  const { tool } = props;
  const t = useTranslations("tools"),
    panelId = useId();
  const { value, pending, fields, save } = useToolSave(props);
  const [expanded, setExpanded] = useState(false);
  const missing = isToolMissing(tool);
  const external = tool.source === "mcp" || tool.source === "composio";
  const disabled = pending || missing;
  return (
    <li className="min-w-0 py-3" aria-busy={pending}>
      <div className="flex min-w-0 flex-col gap-2 md:flex-row md:items-start md:justify-between md:gap-6">
        <ToolTitle
          tool={value}
          expanded={expanded}
          panelId={panelId}
          onToggle={() => setExpanded((on) => !on)}
        />
        <ToggleGroup
          type="single"
          value={value.policy}
          disabled={disabled}
          aria-label={t("policy") + " · " + tool.modelName}
          className="w-full md:w-auto"
          onValueChange={(policy) => {
            // Radix reports "" when the selected item is clicked again; a policy is always one of the three.
            if (policy) void save({ policy: policy as AppTool["policy"] });
          }}
        >
          {TOOL_POLICIES.map((policy) => (
            <ToggleGroupItem key={policy} value={policy}>
              {t("policies." + policy)}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </div>
      {missing && (
        <p className="text-muted-foreground text-sm">{t(external ? "missingTool" : "inactiveTool")}</p>
      )}
      {value.needsReview && (
        <Button
          variant="outline"
          size="sm"
          className="mt-2"
          pending={pending}
          disabled={disabled}
          aria-label={t("review") + " · " + tool.modelName}
          onClick={() => void save({ reviewed: true })}
        >
          {t("review")}
        </Button>
      )}
      {expanded && <ToolDetailPanel id={panelId} tool={value} disabled={disabled} save={save} />}
      {fields.length > 0 && (
        <div role="alert">
          {fields.map((field, index) => (
            <p key={index} className="text-destructive text-sm">
              <code>{field.field}</code>
              {" — "}
              {t("fields." + fieldMessage(field.code))}
            </p>
          ))}
        </div>
      )}
    </li>
  );
}
