"use client";
import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/Button";
import {
  AlertDialog,
  AlertDialogTrigger,
  AlertDialogContent,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
} from "@/components/ui/AlertDialog";
import { lineText } from "@/components/lines";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { ToolRow } from "../components/ToolRow";
import { ComposioKeyDialog } from "./ComposioKeyDialog";
import { ToolkitPicker } from "./ToolkitPicker";
import { ConnectedAccounts } from "./ConnectedAccounts";
import { deleteComposio, refreshComposio } from "./api";
import type { ComposioSettings } from "./types";
const SANDBOX_TOOLS = new Set(["COMPOSIO_REMOTE_BASH_TOOL", "COMPOSIO_REMOTE_WORKBENCH"]);
export function ComposioPanel({ orgId, settings }: { orgId: string; settings: ComposioSettings }) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [pending, setPending] = useState(false),
    [confirm, setConfirm] = useState(false);
  async function run(remove: boolean) {
    if (pending) return;
    setPending(true);
    try {
      if (remove) {
        await deleteComposio(orgId, locale);
        setConfirm(false);
      } else await refreshComposio(orgId, locale);
      notify.success(t(remove ? "removed" : "toolsRefreshed"));
      router.refresh();
    } catch (error) {
      notify.error(error);
      router.refresh();
    } finally {
      setPending(false);
    }
  }
  return (
    <div className="min-w-0 space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h2 className={"text-lg font-semibold " + lineText.cmp}>Composio</h2>
          <p className="text-muted-foreground mt-2 text-sm">
            {t(settings.hasKey ? "keySet" : "unconfigured")}
          </p>
          <p
            role="status"
            className={
              (settings.status === "unavailable" || settings.status === "rejected"
                ? "text-destructive"
                : "text-muted-foreground") + " mt-2 text-sm"
            }
          >
            {t("status." + settings.status)}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <ComposioKeyDialog orgId={orgId} hasKey={settings.hasKey} />
          {settings.hasKey && (
            <AlertDialog
              open={confirm}
              onOpenChange={(value) => {
                if (!pending) setConfirm(value);
              }}
            >
              <AlertDialogTrigger asChild>
                <Button variant="outline">{t("removeComposio")}</Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogTitle>{t("removeComposio")}</AlertDialogTitle>
                <AlertDialogDescription>{t("removeHint")}</AlertDialogDescription>
                <AlertDialogFooter>
                  <AlertDialogCancel disabled={pending}>{t("cancel")}</AlertDialogCancel>
                  <Button variant="destructive" pending={pending} onClick={() => void run(true)}>
                    {t("remove")}
                  </Button>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
        </div>
      </div>
      {settings.hasKey && <ToolkitPicker orgId={orgId} toolkits={settings.toolkits} />}
      {settings.configured && (
        <>
          <div>
            <div className="flex flex-wrap items-center justify-between gap-4">
              <h3 className="font-semibold">{t("metaTools")}</h3>
              <Button variant="outline" pending={pending} onClick={() => void run(false)}>
                {t("refreshTools")}
              </Button>
            </div>
            {settings.tools?.length ? (
              <ul className="divide-border divide-y">
                {settings.tools.map((tool) => (
                  <li key={`${tool.id}-${tool.policy}-${tool.needsReview}`} className="min-w-0">
                    <ul>
                      <ToolRow orgId={orgId} tool={tool} />
                    </ul>
                    {SANDBOX_TOOLS.has(tool.name) && tool.policy === "off" && (
                      <p className="text-muted-foreground pb-4 text-sm">{t("sandboxOff")}</p>
                    )}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-muted-foreground mt-4 text-sm">{t("noTools")}</p>
            )}
          </div>
          <ConnectedAccounts key={orgId + settings.toolkits.join(",")} orgId={orgId} />
        </>
      )}
    </div>
  );
}
