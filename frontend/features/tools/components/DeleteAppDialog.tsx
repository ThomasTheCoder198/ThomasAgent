"use client";
import { useLocale, useTranslations } from "next-intl";
import type { Locale } from "@/i18n/config";
import { deleteApp } from "../api";
import { DeleteSourceDialog } from "./DeleteSourceDialog";

export function DeleteAppDialog({ orgId, appId, name }: { orgId: string; appId: string; name: string }) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale;
  return (
    <DeleteSourceDialog
      triggerLabel={t("delete")}
      title={t("deleteTitle", { name })}
      body={t("deleteBody")}
      cancelLabel={t("cancel")}
      deletedMessage={t("deleted")}
      onDelete={() => deleteApp(orgId, appId, locale)}
    />
  );
}
