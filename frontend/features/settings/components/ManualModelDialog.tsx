"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { RequiredLegend } from "@/components/ui/Field";
import type { Provider } from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";
import { createModel } from "../api";
import {
  emptyModelFields,
  modelInput,
  validateModel,
  type ModelProblems,
  type ModelField,
} from "../model-form";
import { ModelFormFields } from "./ModelFormFields";

function coreProblems(err: unknown): ModelProblems {
  if (!(err instanceof ApiError)) return {};
  if (err.code === ErrorCode.LLM_NAME_TAKEN) return { modelRef: "invalid" };
  const fields = err.details?.fields;
  if (!Array.isArray(fields)) return {};
  const knownFields = emptyModelFields();
  const problems: ModelProblems = {};
  for (const item of fields) {
    if (item && typeof item.field === "string" && Object.hasOwn(knownFields, item.field)) {
      problems[item.field as ModelField] = item.code === "REQUIRED" ? "required" : "invalid";
    }
  }
  return problems;
}

export function ManualModelDialog({
  provider,
  onOpenChange,
}: {
  provider: Provider;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("settings");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const [fields, setFields] = useState(emptyModelFields);
  const [problems, setProblems] = useState<ModelProblems>({});
  const [saving, setSaving] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    const found = validateModel(fields);
    setProblems(found);
    if (Object.keys(found).length) return;
    setSaving(true);
    try {
      await createModel(modelInput(provider.id, fields), locale);
      notify.success(t("modelSaved"));
      onOpenChange(false);
      router.refresh();
    } catch (err) {
      setProblems(coreProblems(err));
      notify.error(err);
    } finally {
      setSaving(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!saving) onOpenChange(open);
      }}
    >
      <DialogContent>
        <DialogHeading title={t("addModelManually")} description={t("manualModelBody")} />
        <p className="shrink-0 truncate text-sm font-medium" title={provider.name}>
          {provider.name}
        </p>
        <form onSubmit={(event) => void submit(event)} noValidate className="flex flex-col gap-4">
          <fieldset disabled={saving} className="flex min-w-0 flex-col gap-4">
            <ModelFormFields
              provider={provider}
              fields={fields}
              problems={problems}
              onChange={(next) => setFields((current) => ({ ...current, ...next }))}
            />
          </fieldset>
          <RequiredLegend>{t("settingsRequiredLegend")}</RequiredLegend>
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="ghost" disabled={saving}>
                {common("cancel")}
              </Button>
            </DialogClose>
            <Button type="submit" pending={saving}>
              {common("save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
