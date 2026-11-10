"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/Button";
import { Dialog, DialogContent, DialogHeading } from "@/components/ui/Dialog";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Model, Provider } from "@/features/registry/types";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";
import { listModelsPage } from "../api";
import { modelFacts } from "../model-facts";
import { ModelDeleteDialog } from "./ModelDeleteDialog";
import { ModelEditDialog } from "./ModelEditDialog";

/** The provider's stored models with Edit and Delete per row (first page, 20 rows). */
export function ProviderModelsDialog({
  provider,
  onOpenChange,
}: {
  provider: Provider;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("settings");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const [models, setModels] = useState<Model[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [version, setVersion] = useState(0);
  const [editing, setEditing] = useState<Model | null>(null);
  const [deleting, setDeleting] = useState<Model | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    listModelsPage(locale, provider.id)(null, PAGE_SIZE.models, "", controller.signal)
      .then(({ data }) => {
        setModels(data);
        setError(null);
      })
      .catch((err: unknown) => {
        if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
      });
    return () => controller.abort();
  }, [locale, provider.id, version]);

  const changed = () => {
    setVersion((v) => v + 1);
    router.refresh();
  };

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeading title={t("modelsOf", { name: provider.name })} />
        {error && <InlineAlert title={error} />}
        {models && models.length === 0 && <p className="text-muted-foreground text-sm">{t("noModels")}</p>}
        <ul aria-label={t("models")} className="flex flex-col">
          {models?.map((m) => (
            <li key={m.id} className="border-divider flex items-center gap-3 border-b py-3 last:border-b-0">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium" title={m.displayName}>
                  {m.displayName}
                  {m.editedFields && m.editedFields.length > 0 && (
                    <span className="text-muted-foreground ml-2 text-xs font-normal">{t("fieldEdited")}</span>
                  )}
                </p>
                <p className="text-muted-foreground truncate text-sm" title={m.modelRef}>
                  {[m.modelRef, modelFacts(m)].filter(Boolean).join(" · ")}
                </p>
              </div>
              <Button variant="ghost" size="sm" onClick={() => setEditing(m)}>
                {t("edit")}
              </Button>
              <Button variant="ghost" size="sm" onClick={() => setDeleting(m)}>
                {t("deleteModel")}
              </Button>
            </li>
          ))}
        </ul>
        {editing && (
          <ModelEditDialog
            provider={provider}
            model={editing}
            onSaved={changed}
            onOpenChange={(open) => !open && setEditing(null)}
          />
        )}
        {deleting && (
          <ModelDeleteDialog
            model={deleting}
            onDeleted={changed}
            onOpenChange={(open) => !open && setDeleting(null)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
