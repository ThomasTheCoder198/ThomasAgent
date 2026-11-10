"use client";

import { useLocale, useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";
import { EmptyState } from "@/features/shell/EmptyState";
import type { Locale } from "@/i18n/config";
import { PagedList } from "../components/PagedList";
import { SourceRow } from "../components/SourceRow";
import { mcpPage } from "../contract";
import { mcpServersSource } from "../pages";
import { McpStatus } from "./McpStatus";

/** The MCP tab: one page of ruled server rows; the status dot says whether the last check worked. */
export function McpServerList({ orgId }: { orgId: string }) {
  const t = useTranslations("mcp"),
    locale = useLocale() as Locale;
  return (
    <PagedList
      label={t("title")}
      source={mcpServersSource(orgId, locale)}
      getId={(server) => server.id}
      skeleton={<Skeleton className="h-14 w-full" />}
      empty={<EmptyState title={t("emptyTitle")} body={t("emptyBody")} line="mcp" level="h2" />}
      row={(server) => (
        <SourceRow
          href={mcpPage(server.id)}
          line="mcp"
          name={server.name}
          meta={`${server.slug} · ${t(`transport.${server.transport}`)} · ${t(`auth.${server.authKind}`)}`}
        >
          <span className="text-muted-foreground">{t("toolCount", { count: server.toolCount })}</span>
          <McpStatus status={server.status} />
        </SourceRow>
      )}
    />
  );
}
