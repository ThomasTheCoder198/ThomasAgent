"use client";
import { useLocale, useTranslations } from "next-intl";
import type { Locale } from "@/i18n/config";
import { DeleteSourceDialog } from "../components/DeleteSourceDialog";
import { deleteMcpServer } from "./api";
import type { MCPServer } from "./types";

export function DeleteMcpServerDialog({ orgId, server }: { orgId: string; server: MCPServer }) {
  const t = useTranslations("mcp"),
    locale = useLocale() as Locale;
  return (
    <DeleteSourceDialog
      triggerLabel={t("delete")}
      title={t("deleteTitle", { name: server.name })}
      body={t("deleteHint")}
      cancelLabel={t("cancel")}
      deletedMessage={t("deleted")}
      onDelete={() => deleteMcpServer(orgId, server.id, locale)}
    />
  );
}
