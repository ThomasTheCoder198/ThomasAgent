"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";

import { Button } from "@/components/ui/Button";
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeading } from "@/components/ui/Dialog";
import { InlineAlert } from "@/components/ui/InlineAlert";
import type { Provider } from "@/features/registry/types";
import { useHydrated } from "@/hooks/useHydrated";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { createProvider, syncProvider, testProvider, updateProvider } from "../api";
import {
  createInput,
  editInput,
  initialFields,
  problemsFromError,
  validateProvider,
  type FieldProblems,
  type ProviderFields,
} from "../provider-form";
import { ManualModelDialog } from "./ManualModelDialog";
import { ProviderFormFields } from "./ProviderFormFields";

type Props = {
  /** Set to edit that provider: its kind is fixed and the key stays unless a new one is typed. */
  provider?: Provider;
  onOpenChange: (open: boolean) => void;
};

/** The key field is write-only: it is never prefilled and never shown again after saving. */
export function ProviderDialog({ provider, onOpenChange }: Props) {
  const t = useTranslations("settings");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const hydrated = useHydrated();
  // A new provider that was saved but failed its test stays open for correction; later saves then update it.
  const [created, setCreated] = useState<Provider>();
  const target = provider ?? created;
  const editing = target !== undefined;
  const [unreachable, setUnreachable] = useState<ApiError>();
  const [fields, setFields] = useState<ProviderFields>(() => initialFields(provider));
  const [sync, setSync] = useState(true);
  const [problems, setProblems] = useState<FieldProblems>({});
  const [manualProvider, setManualProvider] = useState<Provider>();
  const [saving, setSaving] = useState(false);

  function offerManual(err: unknown, saved: Provider): boolean {
    notify.error(err);
    if (err instanceof ApiError && err.code === ErrorCode.LLM_PROVIDER_SYNC_UNSUPPORTED) {
      setManualProvider(saved);
      return true;
    }
    // Stay open with the host problem inline, so the operator can fix the URL and test again.
    if (err instanceof ApiError && err.code === ErrorCode.LLM_PROVIDER_UNREACHABLE) {
      setUnreachable(err);
      return true;
    }
    return false;
  }

  async function save(test: boolean) {
    setUnreachable(undefined);
    const saved = target
      ? await updateProvider(target.id, editInput(target, fields), locale)
      : await createProvider(createInput(fields), locale);
    setCreated(saved);
    notify.success(t("providerSaved", { name: saved.name }));
    router.refresh();
    if (test) {
      try {
        const result = await testProvider(saved.id, locale);
        notify.success(t("providerTested", { count: result.modelCount }));
      } catch (err) {
        if (offerManual(err, saved)) return;
      }
    } else if (!target && sync) {
      try {
        await syncProvider(saved.id, locale);
      } catch (err) {
        if (offerManual(err, saved)) return;
      }
      router.refresh();
    }
    onOpenChange(false);
  }

  async function submit(event: FormEvent, test = false) {
    event.preventDefault();
    const found = validateProvider(fields, editing);
    setProblems(found);
    if (Object.keys(found).length > 0) return;
    setSaving(true);
    try {
      await save(test);
    } catch (err) {
      const fromCore = problemsFromError(err);
      if (Object.keys(fromCore).length > 0) setProblems(fromCore);
      notify.error(err);
    } finally {
      setSaving(false);
    }
  }

  if (manualProvider) return <ManualModelDialog provider={manualProvider} onOpenChange={onOpenChange} />;

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeading
          title={editing ? t("editProvider") : t("addProvider")}
          description={t("addProviderBody")}
        />
        <form method="post" onSubmit={(e) => void submit(e)} noValidate className="flex flex-col gap-4">
          <fieldset disabled={saving} className="flex min-w-0 flex-col gap-4">
            <ProviderFormFields
              fields={fields}
              onChange={(next) => setFields((current) => ({ ...current, ...next }))}
              problems={problems}
              editing={editing}
              baseUrlDirty={!!target && fields.baseUrl.trim() !== target.baseUrl}
              sync={sync}
              onSyncChange={setSync}
            />
          </fieldset>
          {unreachable && <InlineAlert title={unreachable.message} />}
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="ghost">
                {common("cancel")}
              </Button>
            </DialogClose>
            <Button
              type="button"
              variant="secondary"
              disabled={!hydrated || saving}
              onClick={(event) => void submit(event, true)}
            >
              {t("saveAndTest")}
            </Button>
            <Button type="submit" disabled={!hydrated} pending={saving}>
              {!editing && sync ? t("saveAndSync") : t("saveProvider")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
