"use client";
import { useId, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/Select";
import { Switch } from "@/components/ui/Switch";
import { Label } from "@/components/ui/Label";
import type { Locale } from "@/i18n/config";
import type { AppTool, UpdateToolRequest } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { updateTool } from "../api";
import { TOOL_POLICIES } from "../contract";
import { fieldErrors, fieldMessage } from "../format";
type Props = { orgId: string; tool: AppTool; update?: (patch: UpdateToolRequest) => Promise<AppTool> };
export function ToolRow({ orgId, tool, update }: Props) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    notify = useNotify(),
    router = useRouter(),
    id = useId();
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
  const disabled = pending || !tool.inActiveVersion;
  return (
    <li
      className="grid min-w-0 gap-4 py-6 md:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] md:gap-x-8"
      aria-busy={pending}
    >
      <div>
        <h3 className="font-mono text-sm font-medium break-all">{tool.modelName}</h3>
        <p className="text-muted-foreground text-sm break-words">{tool.description}</p>
        {!tool.inActiveVersion && <p className="text-muted-foreground text-sm">{t("inactiveTool")}</p>}
      </div>
      <div className="flex flex-wrap items-start gap-6">
        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-policy`}>{t("policy")}</Label>
          <Select
            value={value.policy}
            disabled={disabled}
            onValueChange={(policy) => void save({ policy: policy as AppTool["policy"] })}
          >
            <SelectTrigger
              id={`${id}-policy`}
              aria-label={`${t("policy")} · ${tool.modelName}`}
              className="w-44"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {TOOL_POLICIES.map((policy) => (
                <SelectItem key={policy} value={policy}>
                  {t(`policies.${policy}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="flex min-h-11 min-w-0 flex-1 flex-col gap-2">
          <Label htmlFor={`${id}-public`} className="inline-flex min-h-11 items-center md:min-h-0">
            {t("public")}
          </Label>
          <div className="flex min-h-11 items-center">
            <Switch
              id={`${id}-public`}
              aria-label={`${t("public")} · ${tool.modelName}`}
              checked={value.public}
              disabled={disabled || !tool.manifestPublic}
              aria-describedby={`${id}-hint`}
              onCheckedChange={(publicValue) => void save({ public: publicValue })}
            />
          </div>
          <p id={`${id}-hint`} className="text-muted-foreground text-sm">
            {!tool.manifestPublic ? t("publicHint") : t("widgetHint")}
          </p>
        </div>
      </div>
      <dl className="text-muted-foreground flex flex-wrap gap-x-6 gap-y-2 text-sm md:col-span-2">
        {[
          [t("readOnly"), t(tool.readOnly ? "yes" : "no")],
          [t("idempotent"), t(tool.idempotent ? "yes" : "no")],
          [t("timeout"), `${tool.timeoutMs} ms`],
          [t("failureMode"), tool.failureMode ? t(tool.failureMode) : t("unavailable")],
        ].map(([label, fact]) => (
          <div key={label} className="flex gap-2">
            <dt>{label}</dt>
            <dd>{tool.inActiveVersion ? fact : t("unavailable")}</dd>
          </div>
        ))}
      </dl>
      {fields.length > 0 && (
        <div role="alert">
          {fields.map((field, index) => (
            <p key={index} className="text-destructive text-sm">
              <code>{field.field}</code>
              {" — "}
              {t(`fields.${fieldMessage(field.code)}`)}
            </p>
          ))}
        </div>
      )}
    </li>
  );
}
