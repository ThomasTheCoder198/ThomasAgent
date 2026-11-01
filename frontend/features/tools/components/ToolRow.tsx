"use client";
import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import { Badge } from "@/components/ui/Badge";
import { lineText } from "@/components/lines";
import type { Locale } from "@/i18n/config";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { updateTool } from "../api";
import { fieldErrors, fieldMessage } from "../format";
import { ToolControls, ToolFacts } from "./ToolControls";
import { isToolMissing } from "../tool-state";
type Props = { orgId: string; tool: AppTool; update?: (patch: UpdateToolRequest) => Promise<AppTool> };
function ToolName({ tool }: { tool: AppTool }) {
  const t = useTranslations("tools");
  const sourceLine = tool.source === "composio" ? "cmp" : (tool.source ?? "app");
  const external = tool.source === "mcp" || tool.source === "composio";
  return (
    <>
      <h3 className={"font-mono text-sm font-medium break-all " + lineText[sourceLine]}>{tool.modelName}</h3>
      <p className="text-muted-foreground text-sm break-words">{tool.description}</p>
      {isToolMissing(tool) && (
        <p className="text-muted-foreground text-sm">{t(external ? "missingTool" : "inactiveTool")}</p>
      )}
    </>
  );
}
export function ToolRow({ orgId, tool, update }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    notify = useNotify(),
    router = useRouter();
  const [value, setValue] = useState(tool),
    [pending, setPending] = useState(false),
    [fields, setFields] = useState<ReturnType<typeof fieldErrors>>([]);
  async function save(patch: UpdateToolRequest) {
    if (pending) return;
    const previous = value;
    setValue({ ...value, ...patch });
    setPending(true);
    setFields([]);
    try {
      setValue(await (update ? update(patch) : updateTool(orgId, tool.id, patch, locale)));
      notify.success(t("saved"));
      router.refresh();
    } catch (error) {
      setValue(previous);
      setFields(fieldErrors(error));
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  const disabled = pending || isToolMissing(tool);
  return (
    <li
      className="grid min-w-0 gap-4 py-6 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] md:gap-x-8"
      aria-busy={pending}
    >
      <div>
        <ToolName tool={tool} />
        {value.needsReview && (
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Badge variant="warning">{t("needsReview")}</Badge>
            <Button
              variant="outline"
              pending={pending}
              disabled={disabled}
              aria-label={t("review") + " · " + tool.modelName}
              onClick={() => void save({ reviewed: true })}
            >
              {t("review")}
            </Button>
          </div>
        )}
      </div>
      <ToolControls tool={value} disabled={disabled} save={save} />
      <ToolFacts tool={tool} />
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
