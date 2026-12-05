"use client";

import { useCallback, useState } from "react";
import { RefreshCw } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/Button";
import type { Locale } from "@/i18n/config";
import type { AppTool } from "@/lib/core/types";
import { useCan } from "@/lib/permissions/useCan";
import { useNotify } from "@/lib/useNotify";
import { ToolList } from "../components/ToolList";
import { composioToolsSource } from "../pages";
import { COMPOSIO_CAPACITY_NOTICE_RATIO, COMPOSIO_META_TOOLS } from "./constants";
import { ToolkitCatalog } from "./ToolkitCatalog";
import { refreshComposio } from "./api";
import type { ComposioSettings } from "./types";

type Props = {
  orgId: string;
  settings: ComposioSettings;
  /** Changes on every server render; remounts the tool list after a refresh. */
  renderKey: string;
};

function useRefreshTools(orgId: string) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale,
    router = useRouter(),
    notify = useNotify();
  const [pending, setPending] = useState(false);
  async function refresh() {
    if (pending) return;
    setPending(true);
    try {
      await refreshComposio(orgId, locale);
      notify.success(t("toolsRefreshed"));
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
      router.refresh();
    }
  }
  return { pending, refresh };
}

const isMetaTool = (name: string): name is (typeof COMPOSIO_META_TOOLS)[number] =>
  (COMPOSIO_META_TOOLS as readonly string[]).includes(name);

function MetaTools({ orgId, settings, renderKey }: Props) {
  const t = useTranslations("composio"),
    locale = useLocale() as Locale;
  const { pending, refresh } = useRefreshTools(orgId);
  const canUpdate = useCan("tools.update");
  // Composio writes a meta tool's name and description for the model; the operator reads the catalog's wording.
  const present = useCallback(
    (tool: AppTool) => {
      const name = [tool.name, tool.modelName].find(isMetaTool);
      return name ? { title: t(`meta.${name}.title`), summary: t(`meta.${name}.summary`) } : undefined;
    },
    [t],
  );
  return (
    <section aria-labelledby="composio-meta-tools" className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div className="min-w-0 flex-1 basis-80 space-y-1">
          <h3 id="composio-meta-tools" className="text-lg font-semibold">
            {t("metaTools")}
          </h3>
          <p className="text-muted-foreground max-w-prose text-sm">{t("metaToolsHint")}</p>
        </div>
        {canUpdate && (
          <Button
            variant="outline"
            size="sm"
            pending={pending}
            disabled={settings.toolkits.length === 0}
            onClick={() => void refresh()}
          >
            {!pending && <RefreshCw aria-hidden />}
            {t("refreshTools")}
          </Button>
        )}
      </div>
      <ToolList
        key={renderKey}
        orgId={orgId}
        source={composioToolsSource(orgId, locale)}
        empty={t("noTools")}
        present={present}
      />
    </section>
  );
}

/**
 * The Composio tab. The API key belongs to the platform, so the tab has nothing to configure or remove: it is the
 * toolkit catalog to connect from, then the meta tools the org's Agents get. It speaks about the platform only when
 * something is wrong (no key, or Composio refusing or failing). Accounts belong to the organization, not to a member.
 */
export function ComposioPanel({ orgId, settings, renderKey }: Props) {
  const t = useTranslations("composio");
  if (!settings.configured) return <p className="text-muted-foreground max-w-prose">{t("unconfigured")}</p>;
  const failed = settings.status === "unavailable" || settings.status === "rejected";
  const showCapacity = settings.toolkits.length / settings.maxToolkits >= COMPOSIO_CAPACITY_NOTICE_RATIO;
  return (
    <div className="min-w-0 space-y-10">
      {failed && (
        <p role="alert" className="text-destructive text-sm">
          {t("status." + settings.status)}
        </p>
      )}
      <section aria-labelledby="composio-catalog" className="min-w-0 space-y-4">
        <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1">
          <div className="min-w-0 space-y-1">
            <h3 id="composio-catalog" className="text-lg font-semibold">
              {t("catalog")}
            </h3>
            <p className="text-muted-foreground text-sm">{t("sharedNote")}</p>
          </div>
          {showCapacity && (
            <p className="text-muted-foreground text-sm" aria-live="polite">
              {t("enabledCount", { count: settings.toolkits.length, max: settings.maxToolkits })}
            </p>
          )}
        </div>
        <ToolkitCatalog
          orgId={orgId}
          enabledToolkits={settings.toolkits}
          maxToolkits={settings.maxToolkits}
        />
      </section>
      <MetaTools orgId={orgId} settings={settings} renderKey={renderKey} />
    </div>
  );
}
