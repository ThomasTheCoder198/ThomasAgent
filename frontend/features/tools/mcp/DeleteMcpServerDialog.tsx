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
import { useNotify } from "@/lib/useNotify";
import type { Locale } from "@/i18n/config";
import { deleteMcpServer } from "./api";
import type { MCPServer } from "./types";
export function DeleteMcpServerDialog({ orgId, server }: { orgId: string; server: MCPServer }) {
  const t = useTranslations("mcp"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [open, setOpen] = useState(false),
    [pending, setPending] = useState(false);
  async function remove() {
    if (pending) return;
    setPending(true);
    try {
      await deleteMcpServer(orgId, server.id, locale);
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
      <AlertDialogContent>
        <AlertDialogTitle className="break-words">{t("deleteTitle", { name: server.name })}</AlertDialogTitle>
        <AlertDialogDescription>{t("deleteHint")}</AlertDialogDescription>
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
