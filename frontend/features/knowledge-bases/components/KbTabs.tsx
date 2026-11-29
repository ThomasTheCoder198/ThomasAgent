"use client";

import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";

import { ConnectorsList } from "../connectors/ConnectorsList";
import { KB_TABS, kbTabHref, parseKbTab, type KbTab } from "../tabs";
import { PAGE_COLUMN } from "../layout";

/**
 * The page-level tabs under the header. The URL (`?tab=`) is the single source of truth: the server page reads it
 * and passes `tab`, a click navigates there, so a tab can be deep-linked and survives a reload.
 */
export function KbTabs({ orgId, tab, list }: { orgId: string; tab: KbTab; list: ReactNode }) {
  const t = useTranslations("kb");
  const router = useRouter();
  const labels: Record<KbTab, string> = { list: t("tabList"), connectors: t("tabConnectors") };
  return (
    <Tabs
      value={tab}
      onValueChange={(next) => router.replace(kbTabHref(orgId, parseKbTab(next)), { scroll: false })}
      className="gap-0"
    >
      <div className="bg-background sticky top-0 z-10">
        <div className={PAGE_COLUMN}>
          <TabsList aria-label={t("tabsLabel")}>
            {KB_TABS.map((value) => (
              <TabsTrigger key={value} value={value}>
                {labels[value]}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
      </div>
      <TabsContent value="list" className={`${PAGE_COLUMN} pt-6 pb-16 outline-none`}>
        {list}
      </TabsContent>
      <TabsContent value="connectors" className={`${PAGE_COLUMN} pt-6 pb-16 outline-none`}>
        <ConnectorsList orgId={orgId} />
      </TabsContent>
    </Tabs>
  );
}
