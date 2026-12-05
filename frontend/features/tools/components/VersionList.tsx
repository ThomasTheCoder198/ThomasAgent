"use client";

import { useState } from "react";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import { useCan } from "@/lib/permissions/useCan";
import { useNotify } from "@/lib/useNotify";
import { activateVersion } from "../api";
import { appVersionsSource } from "../pages";
import { PagedList } from "./PagedList";

/** Versions newest first, five per page. Activating one reloads the page (the server re-renders the lists). */
export function VersionList({ orgId, appId }: { orgId: string; appId: string }) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    format = useFormatter(),
    router = useRouter(),
    notify = useNotify();
  const canActivate = useCan("tools.update");
  const [pending, setPending] = useState<string>();
  async function activate(id: string) {
    if (pending) return;
    setPending(id);
    try {
      await activateVersion(orgId, appId, id, locale);
      notify.success(t("activated"));
      router.refresh();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(undefined);
    }
  }
  return (
    <>
      <p className="text-muted-foreground pb-3 text-sm">{t("activationHint")}</p>
      <PagedList
        label={t("versions")}
        source={appVersionsSource(orgId, appId, locale)}
        getId={(version) => version.id}
        empty={<p className="text-muted-foreground py-6">{t("noVersions")}</p>}
        row={(version) => (
          <li className="flex min-h-11 flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
            <div className="min-w-0">
              <span className="block truncate font-mono" title={version.version}>
                {version.version}
              </span>
              <time dateTime={version.createdAt} className="text-muted-foreground block font-mono text-xs">
                {format.dateTime(new Date(version.createdAt), { dateStyle: "medium", timeStyle: "short" })}
              </time>
            </div>
            {version.active ? (
              <span className="text-sm font-medium">{t("active")}</span>
            ) : canActivate ? (
              <Button
                variant="outline"
                pending={pending === version.id}
                disabled={!!pending}
                onClick={() => void activate(version.id)}
                aria-label={`${t("activate")} ${version.version}`}
              >
                {t("activate")}
              </Button>
            ) : null}
          </li>
        )}
      />
    </>
  );
}
