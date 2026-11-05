"use client";

import { useLocale, useTranslations } from "next-intl";

import { Badge } from "@/components/ui/Badge";
import { Skeleton } from "@/components/ui/Skeleton";
import { EmptyState } from "@/features/shell/EmptyState";
import type { Locale } from "@/i18n/config";
import { APP_CONTRACT_URL, appPage } from "../contract";
import { appsSource } from "../pages";
import { PagedList } from "./PagedList";
import { SourceRow } from "./SourceRow";
import { UploadAppButton } from "./UploadAppDialog";

/** The Apps tab: one page of ruled App rows; the active version and status come from core's summary row. */
export function AppList({ orgId }: { orgId: string }) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale;
  return (
    <PagedList
      label={t("appsList")}
      source={appsSource(orgId, locale)}
      getId={(app) => app.id}
      skeleton={<Skeleton className="h-14 w-full" />}
      empty={
        <EmptyState title={t("empty")} body={t("emptyBody")} line="app" level="h2">
          <a href={APP_CONTRACT_URL} className="text-primary underline">
            {t("contract")}
          </a>
          <UploadAppButton orgId={orgId} />
        </EmptyState>
      }
      row={(app) => (
        <SourceRow
          href={appPage(app.id)}
          line="app"
          name={app.name}
          meta={app.activeVersion ? `${app.slug} · v${app.activeVersion}` : `${app.slug} · ${t("noActive")}`}
        >
          <span className="text-muted-foreground">{t("toolCount", { count: app.toolCount })}</span>
          <Badge variant={app.activeVersion ? "success" : "default"}>
            {t(app.activeVersion ? "active" : "inactive")}
          </Badge>
          <span className="text-primary font-medium">{t("open")}</span>
        </SourceRow>
      )}
    />
  );
}
