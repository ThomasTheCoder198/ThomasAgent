"use client";

import { useId, useState } from "react";
import { ChevronRight } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";

import { lineText, toolLineOf } from "@/components/lines";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/ToggleGroup";
import type { Locale } from "@/i18n/config";
import { fieldErrorsOf, type FieldError } from "@/lib/api/field-errors";
import { cn } from "@/lib/cn";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { updateTool } from "../api";
import { TOOL_POLICIES } from "../contract";
import { useCan } from "@/lib/permissions/useCan";
import { fieldMessage } from "../format";
import { isToolMissing } from "../tool-state";
import { ToolDetailPanel } from "./ToolDetailPanel";

/** A readable title and one-line summary for a tool whose own name and description are written for the model. */
export type ToolPresentation = { title: string; summary: string };

type Props = {
  orgId: string;
  tool: AppTool;
  update?: (patch: UpdateToolRequest) => Promise<AppTool>;
  presentation?: ToolPresentation;
};

function useToolSave({ orgId, tool, update }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    notify = useNotify();
  const [value, setValue] = useState(tool),
    [pending, setPending] = useState(false),
    [fields, setFields] = useState<FieldError[]>([]);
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
      setFields(fieldErrorsOf(error));
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return { value, pending, fields, save };
}

function ToolTitle({ tool, presentation }: Pick<Props, "tool" | "presentation">) {
  const t = useTranslations("tools");
  const line = toolLineOf(tool.source) ?? "app";
  return (
    <div className="min-w-0 flex-1">
      <div className="flex min-w-0 items-baseline gap-2">
        {presentation ? (
          <>
            <h3 className="truncate text-sm font-semibold">{presentation.title}</h3>
            <code className="text-muted-foreground min-w-0 truncate font-mono text-xs" title={tool.modelName}>
              {tool.modelName}
            </code>
          </>
        ) : (
          <h3 className={"truncate font-mono text-sm font-medium " + lineText[line]} title={tool.modelName}>
            {tool.modelName}
          </h3>
        )}
        {tool.public && <Badge variant="primary">{t("publicBadge")}</Badge>}
        {tool.needsReview && <Badge variant="warning">{t("needsReview")}</Badge>}
      </div>
      <p className="text-muted-foreground truncate text-sm" title={tool.description}>
        {presentation?.summary ?? tool.description}
      </p>
    </div>
  );
}

function MissingNote({ missing, source }: { missing: boolean; source: AppTool["source"] }) {
  const t = useTranslations("tools");
  if (!missing) return null;
  const external = source === "mcp" || source === "composio";
  return (
    <p className="text-muted-foreground text-sm md:pl-10">{t(external ? "missingTool" : "inactiveTool")}</p>
  );
}

/** Marking a changed tool reviewed is an update (`tools.update`). */
function ReviewButton({
  canUpdate,
  value,
  pending,
  disabled,
  onReview,
}: {
  canUpdate: boolean;
  value: AppTool;
  pending: boolean;
  disabled: boolean;
  onReview: () => void;
}) {
  const t = useTranslations("tools");
  if (!canUpdate || !value.needsReview) return null;
  return (
    <Button
      variant="outline"
      size="sm"
      className="mt-2 md:ml-10"
      pending={pending}
      disabled={disabled}
      aria-label={t("review") + " · " + value.modelName}
      onClick={onReview}
    >
      {t("review")}
    </Button>
  );
}

function PolicyControl({
  canUpdate,
  value,
  disabled,
  label,
  onChange,
}: {
  canUpdate: boolean;
  value: AppTool;
  disabled: boolean;
  label: string;
  onChange: (policy: AppTool["policy"]) => void;
}) {
  const t = useTranslations("tools");
  // Changing the policy is `tools.update`; a reader sees the policy as text, with no control.
  if (!canUpdate)
    return <span className="text-muted-foreground text-sm">{t("policies." + value.policy)}</span>;
  return (
    <ToggleGroup
      type="single"
      value={value.policy}
      disabled={disabled}
      aria-label={label}
      className="w-full md:w-auto"
      onValueChange={(policy) => {
        // Radix reports "" when the selected item is clicked again; a policy is always one of the three.
        if (policy) onChange(policy as AppTool["policy"]);
      }}
    >
      {TOOL_POLICIES.map((policy) => (
        <ToggleGroupItem key={policy} value={policy}>
          {t("policies." + policy)}
        </ToggleGroupItem>
      ))}
    </ToggleGroup>
  );
}

/**
 * One tool: a chevron that opens its details, its name over one line of what it does, and the policy as a three-way
 * group that saves on click. Everything else (the model's description, widget switch, facts) lives under the chevron.
 */
export function ToolRow(props: Props) {
  const { tool, presentation } = props;
  const t = useTranslations("tools"),
    panelId = useId();
  const { value, pending, fields, save } = useToolSave(props);
  // Policy and review are changes to the tool (`tools.update`); a reader sees the policy as text.
  const canUpdate = useCan("tools.update");
  const [expanded, setExpanded] = useState(false);
  const missing = isToolMissing(tool);
  const disabled = pending || missing;
  const toggleLabel = t(expanded ? "collapse" : "details");
  return (
    <li className="min-w-0 py-3" aria-busy={pending}>
      <div className="flex min-w-0 flex-col gap-2 md:flex-row md:items-center md:gap-6">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <Button
            variant="ghost"
            size="icon-sm"
            className="text-muted-foreground shrink-0"
            aria-expanded={expanded}
            aria-controls={panelId}
            aria-label={toggleLabel + " · " + tool.modelName}
            title={toggleLabel}
            onClick={() => setExpanded((on) => !on)}
          >
            <ChevronRight
              aria-hidden
              className={cn("ease-out-expo transition-transform duration-150", expanded && "rotate-90")}
            />
          </Button>
          <ToolTitle tool={value} presentation={presentation} />
        </div>
        <PolicyControl
          canUpdate={canUpdate}
          value={value}
          disabled={disabled}
          label={t("policy") + " · " + tool.modelName}
          onChange={(policy) => void save({ policy })}
        />
      </div>
      <MissingNote missing={missing} source={tool.source} />
      <ReviewButton
        canUpdate={canUpdate}
        value={value}
        pending={pending}
        disabled={disabled}
        onReview={() => void save({ reviewed: true })}
      />
      {expanded && (
        <ToolDetailPanel id={panelId} tool={value} disabled={disabled || !canUpdate} save={save} />
      )}
      {fields.length > 0 && (
        <div role="alert" className="md:pl-10">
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
