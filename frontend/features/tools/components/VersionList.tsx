"use client";
import { useState } from "react";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import type { AppVersion } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";
import { activateVersion } from "../api";
export function VersionList({
  orgId,
  appId,
  versions,
}: {
  orgId: string;
  appId: string;
  versions: AppVersion[];
}) {
  const t = useTranslations("tools"),
    locale = useLocale() as Locale,
    format = useFormatter(),
    router = useRouter(),
    notify = useNotify();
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
      <p className="text-muted-foreground py-4 text-sm">{t("activationHint")}</p>
      <ul className="divide-border divide-y">
        {versions.map((version) => (
          <li key={version.id} className="flex flex-wrap items-center justify-between gap-4 py-4">
            <div className="min-w-0">
              <span className="font-mono break-all">{version.version}</span>
              <time
                dateTime={version.createdAt}
                className="text-muted-foreground mt-1 block font-mono text-xs"
              >
                {format.dateTime(new Date(version.createdAt), { dateStyle: "medium", timeStyle: "short" })}
              </time>
            </div>
            {version.active ? (
              <span className="text-sm font-medium">{t("active")}</span>
            ) : (
              <Button
                variant="outline"
                pending={pending === version.id}
                disabled={!!pending}
                onClick={() => void activate(version.id)}
                aria-label={`${t("activate")} ${version.version}`}
              >
                {t("activate")}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </>
  );
}
