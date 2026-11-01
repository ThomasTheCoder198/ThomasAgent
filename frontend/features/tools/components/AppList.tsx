"use client";
import Link from "next/link";
import { useTranslations } from "next-intl";
import type { AppSummary } from "@/lib/core/types";
import { EmptyState } from "@/features/shell/EmptyState";
import { APP_CONTRACT_URL, appPage } from "../contract";
import { UploadAppButton } from "./UploadAppDialog";
export function AppList({ apps, orgId }: { apps: AppSummary[]; orgId: string }) {
  const t = useTranslations("tools");
  if (!apps.length)
    return (
      <EmptyState title={t("empty")} body={t("emptyBody")} line="app" level="h2">
        <a href={APP_CONTRACT_URL} className="text-primary underline">
          {t("contract")}
        </a>
        <UploadAppButton orgId={orgId} />
      </EmptyState>
    );
  return (
    <ul className="divide-border divide-y border-y">
      {apps.map((app) => (
        <li key={app.id}>
          <Link
            href={appPage(app.id)}
            className="hover:bg-accent focus-visible:ring-ring grid gap-4 py-5 focus-visible:ring-2 md:grid-cols-[2fr_1fr_1fr] md:items-center"
          >
            <div className="min-w-0">
              <span className="font-semibold break-words">{app.name}</span>
              <p className="text-muted-foreground font-mono text-sm break-all">{app.slug}</p>
            </div>
            <div className="text-sm">
              <p className="text-muted-foreground">{t("activeVersion")}</p>
              <p className="font-mono">{app.activeVersion || t("noActive")}</p>
              <p>{t("toolCount", { count: app.toolCount })}</p>
            </div>
            <div className="text-sm">
              <p className="text-muted-foreground">{t("lastCall")}</p>
              <p>{t("unavailable")}</p>
            </div>
          </Link>
        </li>
      ))}
    </ul>
  );
}
