"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";

import { Button } from "@/components/ui/Button";
import { Skeleton } from "@/components/ui/Skeleton";
import type { Locale } from "@/i18n/config";
import { PagedList } from "../components/PagedList";
import { composioAccountsSource } from "../pages";

/** Connected accounts, five per page. "Làm mới" remounts the list so it asks core for page one again. */
export function ConnectedAccounts({ orgId }: { orgId: string }) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale;
  const [reload, setReload] = useState(0);
  return (
    <div className="min-w-0 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h3 className="font-semibold">{t("accounts")}</h3>
        <Button variant="outline" onClick={() => setReload((n) => n + 1)}>
          {t("refreshAccounts")}
        </Button>
      </div>
      <PagedList
        key={reload}
        label={t("accounts")}
        source={composioAccountsSource(orgId, locale)}
        getId={(account) => `${account.toolkit}-${account.createdAt}-${account.status}`}
        skeleton={<Skeleton className="h-10 w-full" />}
        empty={<p className="text-muted-foreground text-sm">{t("noAccounts")}</p>}
        row={(account) => (
          <li className="grid min-w-0 gap-1 py-3 sm:grid-cols-3">
            <span className="truncate font-medium" title={account.toolkit}>
              {account.toolkit}
            </span>
            <span className="truncate text-sm" title={account.status}>
              {account.status}
            </span>
            <span className="text-muted-foreground text-sm">
              {t("since", {
                date: account.createdAt
                  ? new Date(account.createdAt).toLocaleDateString(locale)
                  : t("unknownDate"),
              })}
            </span>
          </li>
        )}
      />
    </div>
  );
}
