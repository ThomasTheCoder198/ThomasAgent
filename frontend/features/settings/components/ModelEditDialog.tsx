"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import type { Model, Provider } from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { updateModel } from "../api";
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
              onChange={(next) => setFields((current) => ({ ...current, ...next }))}
            />
          </fieldset>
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
