"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState, type FormEvent } from "react";

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import { Field } from "@/components/ui/Field";
import { Input } from "@/components/ui/Input";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { useNotify } from "@/lib/useNotify";

import { deleteOrganization, listOrganizationsPage } from "./api";
import { NEW_CHAT_ROUTE, orgHome, PLATFORM_ORG_ID, SECONDS_PER_DAY, type Organization } from "./contract";
import { PAGE_SIZE } from "@/lib/pagination";

export function DeleteOrgDialog({ org, onAccepted }: { org: Organization; onAccepted: () => void }) {
  const t = useTranslations("orgs");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (name !== org.name) {
      setError(t("deleteNameMismatch"));
      return;
    }
    setError(undefined);
    setPending(true);
    try {
      await deleteOrganization(org.id, name, locale);
      notify.success(t("deleteAccepted"));
      setOpen(false);
      onAccepted();
      let cursor: string | null = null;
      do {
        const page = await listOrganizationsPage(locale)(
          cursor,
          PAGE_SIZE.orgSwitcher,
          "",
          new AbortController().signal,
        );
        const next = page.data.find(
          (candidate) => candidate.id !== org.id && candidate.ragxStatus !== "deleting",
        );
        if (next) {
          router.replace(orgHome(next.id));
          break;
        }
        cursor = page.page.cursor;
        // No org is left: the chat page offers to create one.
        if (!cursor) router.replace(NEW_CHAT_ROUTE);
      } while (cursor);
      router.refresh();
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === ErrorCode.VALIDATION_FAILED)
        setError(t("deleteNameMismatch"));
      else notify.error(failure);
    } finally {
      setPending(false);
    }
  }

  return (
    <AlertDialog
      open={open}
      onOpenChange={(value) => {
        if (!pending) {
          setOpen(value);
          setName("");
          setError(undefined);
        }
      }}
    >
      <AlertDialogTrigger asChild>
        <Button variant="destructive" disabled={org.id === PLATFORM_ORG_ID}>
          {t("delete")}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("delete")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t("deleteBody", { name: org.name, days: org.deleteRetentionSeconds / SECONDS_PER_DAY })}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <form className="flex flex-col gap-4" onSubmit={submit} noValidate>
          <Field label={t("deleteConfirmName")} required error={error}>
            {(control) => (
              <Input
                {...control}
                value={name}
                onChange={(event) => setName(event.target.value)}
                autoComplete="off"
                disabled={pending}
                required
              />
            )}
          </Field>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={pending}>{common("cancel")}</AlertDialogCancel>
            <Button variant="destructive" type="submit" pending={pending}>
              {t("delete")}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
