"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Model } from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";
import { deleteModel } from "../api";

/** A model still assigned to a role or pinned by an Agent is refused by core; the reason stays inline in the dialog. */
export function ModelDeleteDialog({
  model,
  onDeleted,
  onOpenChange,
}: {
  model: Model;
  onDeleted: () => void;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("settings");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [pending, setPending] = useState(false);
  const [inUse, setInUse] = useState(false);

  async function confirm() {
    setPending(true);
    setInUse(false);
    try {
      await deleteModel(model.id, locale);
      notify.success(t("modelDeleted"));
      onDeleted();
      onOpenChange(false);
    } catch (err) {
      if (err instanceof ApiError && err.code === ErrorCode.LLM_MODEL_IN_USE) setInUse(true);
      else notify.error(err);
    } finally {
      setPending(false);
    }
  }

  return (
    <AlertDialog open onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{`${t("deleteModel")}: ${model.displayName}`}</AlertDialogTitle>
          <AlertDialogDescription>{t("deleteModelBody", { name: model.displayName })}</AlertDialogDescription>
        </AlertDialogHeader>
        {inUse && <InlineAlert title={t("modelInUse")} />}
        <AlertDialogFooter>
          <AlertDialogCancel variant="ghost">{common("cancel")}</AlertDialogCancel>
          <Button variant="destructive" onClick={() => void confirm()} pending={pending}>
            {t("deleteModel")}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
