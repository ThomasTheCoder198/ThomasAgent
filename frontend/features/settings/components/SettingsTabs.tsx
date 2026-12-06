"use client";

import { useTranslations } from "next-intl";
import { useState, type ReactNode } from "react";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { PageHeader } from "@/features/shell/PageHeader";

import type { SettingsTabId } from "../tabs";

export const TAB_PARAM = "tab";

export type SettingsTabView = { id: SettingsTabId; label: string; keepAlive: boolean; panel: ReactNode };

/** The tab lives in the URL, so a reload or a shared link lands on it. `replaceState` avoids a server round trip. */
function writeTab(id: string) {
  const url = new URL(window.location.href);
  url.searchParams.set(TAB_PARAM, id);
  // The scope link only picks the models tab's scope on arrival; it no longer describes the page.
  url.searchParams.delete("scope");
  window.history.replaceState(window.history.state, "", url);
}

/**
 * Page title and, when more than one tab is visible, the tab bar. A lone tab shows no bar: its own heading already
 * names it, so a one-item bar would only repeat that heading.
 */
export function SettingsTabs({ tabs, initialId }: { tabs: SettingsTabView[]; initialId: SettingsTabId }) {
  const t = useTranslations("settings");
  const [active, setActive] = useState<SettingsTabId>(initialId);
  const [only, ...rest] = tabs;
  if (only && rest.length === 0) {
    return (
      <div className="h-full overflow-y-auto">
        <PageHeader title={t("title")} body={t("subtitle")} />
        {only.panel}
      </div>
    );
  }
  return (
    <div className="h-full overflow-y-auto">
      <PageHeader title={t("title")} body={t("subtitle")} />
      <Tabs
        value={active}
        onValueChange={(next) => {
          setActive(next as SettingsTabId);
          writeTab(next);
        }}
        className="gap-0"
      >
        <div className="mx-auto w-full max-w-5xl px-4 pb-6 md:px-6 lg:px-8">
          <TabsList aria-label={t("tabsLabel")}>
            {tabs.map((tab) => (
              <TabsTrigger key={tab.id} value={tab.id}>
                {tab.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
        {tabs.map((tab) => (
          <TabsContent
            key={tab.id}
            value={tab.id}
            forceMount={tab.keepAlive ? true : undefined}
            className="outline-none data-[state=inactive]:hidden"
          >
            {tab.panel}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}
