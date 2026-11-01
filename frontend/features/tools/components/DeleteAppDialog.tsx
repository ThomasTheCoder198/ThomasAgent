"use client";
import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { deleteApp } from "../api";
export function DeleteAppDialog({ orgId, appId, name }: { orgId: string; appId: string; name: string }) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [open, setOpen] = useState(false),
    [pending, setPending] = useState(false);
  async function remove() {
    if (pending) return;
    setPending(true);
    try {
      await deleteApp(orgId, appId, locale);
      notify.success(t("deleted"));
      setOpen(false);
      router.push("/tools");
      router.refresh();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return (
    <AlertDialog
      open={open}
      onOpenChange={(value) => {
        if (!pending) setOpen(value);
      }}
    >
      <AlertDialogTrigger asChild>
        <Button variant="outline" className="text-destructive">
          {t("delete")}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent className="overflow-y-auto">
        <AlertDialogTitle className="break-words">{t("deleteTitle", { name })}</AlertDialogTitle>
        <AlertDialogDescription>{t("deleteBody")}</AlertDialogDescription>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>{t("cancel")}</AlertDialogCancel>
          <Button variant="destructive" pending={pending} onClick={() => void remove()}>
            {t("delete")}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
