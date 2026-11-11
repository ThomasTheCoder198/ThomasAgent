"use client";

import { useState } from "react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import { useNotify } from "@/lib/useNotify";
import { ToolList } from "../components/ToolList";
import { composioToolsSource } from "../pages";
import { COMPOSIO_CAPACITY_NOTICE_RATIO } from "./constants";
import { ToolkitCatalog } from "./ToolkitCatalog";
import { deleteComposio, refreshComposio } from "./api";
import type { ComposioSettings } from "./types";

type Props = {
  orgId: string;
  settings: ComposioSettings;
  /** Changes on every server render; remounts the tool list after a refresh. */
  renderKey: string;
};

function useComposioActions(orgId: string) {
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
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
      router.refresh();
    }
  }
  return { pending, confirm, setConfirm, run };
}

function RemoveComposio({ actions }: { actions: ReturnType<typeof useComposioActions> }) {
  const t = useTranslations("composio");
  const { pending, confirm, setConfirm, run } = actions;
  return (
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
  );
}

/**
 * The Composio tab. The API key belongs to the platform, so the org only sees whether it is configured, the toolkit
 * catalog to connect from, and the meta tools its Agents get. Accounts belong to the organization, not to a member.
 */
export function ComposioPanel({ orgId, settings, renderKey }: Props) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale;
  const actions = useComposioActions(orgId);
  const failed = settings.status === "unavailable" || settings.status === "rejected";
  const showCapacity = settings.toolkits.length / settings.maxToolkits >= COMPOSIO_CAPACITY_NOTICE_RATIO;
  return (
    <div className="min-w-0 space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 flex-1">
          <p>{t(settings.configured ? "platformConfigured" : "unconfigured")}</p>
          <p
            role="status"
            className={(failed ? "text-destructive" : "text-muted-foreground") + " mt-1 font-mono text-xs"}
          >
            {t("status." + settings.status)}
          </p>
        </div>
        {settings.configured && <RemoveComposio actions={actions} />}
      </div>
      {settings.configured && (
        <>
          <section aria-labelledby="composio-catalog" className="min-w-0 space-y-3">
            <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
              <h3 id="composio-catalog" className="font-semibold">
                {t("catalog")}
              </h3>
              {showCapacity && (
                <p className="text-muted-foreground text-sm" aria-live="polite">
                  {t("enabledCount", { count: settings.toolkits.length, max: settings.maxToolkits })}
                </p>
              )}
            </div>
            <p className="text-muted-foreground text-sm">{t("sharedNote")}</p>
            <ToolkitCatalog
              orgId={orgId}
              enabledToolkits={settings.toolkits}
              maxToolkits={settings.maxToolkits}
            />
          </section>
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-4">
              <h3 className="font-semibold">{t("metaTools")}</h3>
              <Button
                variant="outline"
                pending={actions.pending}
                disabled={settings.toolkits.length === 0}
                onClick={() => void actions.run(false)}
              >
                {t("refreshTools")}
              </Button>
            </div>
            <p className="text-muted-foreground text-sm">{t("sandboxOff")}</p>
            <ToolList
              key={renderKey}
              orgId={orgId}
              source={composioToolsSource(orgId, locale)}
              empty={t("noTools")}
            />
          </div>
        </>
      )}
    </div>
  );
}
