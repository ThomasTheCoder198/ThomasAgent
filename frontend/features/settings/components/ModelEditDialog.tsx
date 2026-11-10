"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { RequiredLegend } from "@/components/ui/Field";
import type { Model, ModelEditableField, Provider } from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { resetModelFields, updateModel } from "../api";
import { modelEditFields, modelPatch, validateModel, type ModelProblems } from "../model-form";
import { ModelFormFields } from "./ModelFormFields";

/** Edits a stored model (manual or synced); the model ID is shown but read-only. */
export function ModelEditDialog({
  provider,
  model,
  onSaved,
  onOpenChange,
}: {
  provider: Provider;
  model: Model;
  onSaved: () => void;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("settings");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [fields, setFields] = useState(() => modelEditFields(model));
  const [problems, setProblems] = useState<ModelProblems>({});
  const [saving, setSaving] = useState(false);
  const [resetting, setResetting] = useState(false);
  // The latest server copy: a reset changes which fields count as edited without closing the dialog.
  const [current, setCurrent] = useState(model);

  async function reset(field: ModelEditableField) {
    setResetting(true);
    try {
      const next = await resetModelFields(model.id, [field], locale);
      const restored = modelEditFields(next);
      setCurrent(next);
      // Only the reset field changes in the form; other unsaved edits stay.
      setFields((existing) => ({ ...existing, [field]: restored[field] }));
      notify.success(t("modelFieldReset"));
      onSaved();
    } catch (err) {
      notify.error(err);
    } finally {
      setResetting(false);
    }
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    const found = validateModel(fields);
    setProblems(found);
    if (Object.keys(found).length) return;
    setSaving(true);
    try {
      await updateModel(model.id, modelPatch(fields), locale);
      notify.success(t("modelUpdated"));
      onSaved();
      onOpenChange(false);
    } catch (err) {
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
        <DialogHeading title={t("editModel")} description={t("editModelBody")} />
        <form onSubmit={(event) => void submit(event)} noValidate className="flex flex-col gap-4">
          <fieldset disabled={saving} className="flex min-w-0 flex-col gap-4">
            <ModelFormFields
              provider={provider}
              fields={fields}
              problems={problems}
              refReadOnly
              edited={model.source === "sync" ? { model: current, resetting, onReset: (f) => void reset(f) } : undefined}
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
