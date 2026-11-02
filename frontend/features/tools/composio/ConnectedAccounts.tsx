"use client";
import { useEffect, useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { Button } from "@/components/ui/Button";
import { Skeleton } from "@/components/ui/Skeleton";
import { describeApiError } from "@/lib/api/client";
import { useNotify } from "@/lib/useNotify";
import type { Locale } from "@/i18n/config";
import { listComposioAccounts } from "./api";
import type { ComposioAccount } from "./types";
type AccountState =
  { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; accounts: ComposioAccount[] };
export function ConnectedAccounts({ orgId }: { orgId: string }) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale,
    notify = useNotify();
  const [state, setState] = useState<AccountState>({ kind: "loading" });
  useEffect(() => {
    let active = true;
    void listComposioAccounts(orgId, locale).then(
      (accounts) => {
        if (active) setState({ kind: "ready", accounts });
      },
      (error) => {
        if (active)
          setState({
            kind: "error",
            message: describeApiError(error, t("accountsFailed"), (id) => t("requestId", { id })),
          });
      },
    );
    return () => {
      active = false;
    };
  }, [orgId, locale, t]);
  async function refresh() {
    if (state.kind === "loading") return;
    setState({ kind: "loading" });
    try {
      const accounts = await listComposioAccounts(orgId, locale);
      setState({ kind: "ready", accounts });
      notify.success(t("accountsRefreshed"));
    } catch (error) {
      setState({
        kind: "error",
        message: describeApiError(error, t("accountsFailed"), (id) => t("requestId", { id })),
      });
      notify.error(error);
    }
  }
  return (
    <div className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h3 className="font-semibold">{t("accounts")}</h3>
        <Button variant="outline" pending={state.kind === "loading"} onClick={() => void refresh()}>
          {t("refreshAccounts")}
        </Button>
      </div>
      {state.kind === "loading" && (
        <div aria-label={t("loadingAccounts")} className="space-y-2">
          <Skeleton className="h-6 w-48" />
          <Skeleton className="h-6 w-full" />
        </div>
      )}
      {state.kind === "error" && (
        <p role="alert" className="text-destructive text-sm break-words">
          {state.message}
        </p>
      )}
      {state.kind === "ready" &&
        (state.accounts.length ? (
          <ul className="divide-border divide-y">
            {state.accounts.map((account, index) => (
              <li key={`${account.toolkit}-${index}`} className="grid min-w-0 gap-2 py-3 sm:grid-cols-3">
                <span className="font-medium break-all">{account.toolkit}</span>
                <span className="text-sm break-words">{account.status}</span>
                <span className="text-muted-foreground text-sm">
                  {t("since", {
                    date: account.createdAt
                      ? new Date(account.createdAt).toLocaleDateString(locale)
                      : t("unknownDate"),
                  })}
                </span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground text-sm">{t("noAccounts")}</p>
        ))}
    </div>
  );
}
