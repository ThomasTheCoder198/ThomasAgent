"use client";

import { useLocale, useTranslations } from "next-intl";

import type { Locale } from "@/i18n/config";
import { ToolList } from "../components/ToolList";
import { mcpToolsSource } from "../pages";

/** A server's tools, five per page. Tools the server no longer lists stay in place, muted and disabled. */
export function McpToolList({ orgId, serverId }: { orgId: string; serverId: string }) {
  const t = useTranslations("mcp"),
    locale = useLocale() as Locale;
  return (
    <>
      <p className="text-muted-foreground pb-3 text-sm">{t("reviewHint")}</p>
      <ToolList orgId={orgId} source={mcpToolsSource(orgId, serverId, locale)} empty={t("noTools")} />
    </>
  );
}
