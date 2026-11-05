"use client";

import { usePathname, useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import type { ReactNode } from "react";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/Tabs";
import { TOOLS_TAB_PARAM, TOOLS_TABS, toolsTabOf, type ToolsTab } from "../contract";

type Props = {
  active: ToolsTab;
  /** The server renders only the active pane; the others stay empty until their tab is chosen. */
  panes: Partial<Record<ToolsTab, ReactNode>>;
};

/** Apps · Máy chủ MCP · Composio. The tab lives in `?tab=`, so a reload or a shared link keeps it. No counts: lists have no totals. */
export function SourceTabs({ active, panes }: Props) {
  const t = useTranslations("tools"),
    router = useRouter(),
    pathname = usePathname();
  return (
    <Tabs
      value={active}
      onValueChange={(next) =>
        router.replace(`${pathname}?${TOOLS_TAB_PARAM}=${toolsTabOf(next)}`, { scroll: false })
      }
    >
      <TabsList>
        {TOOLS_TABS.map((tab) => (
          <TabsTrigger key={tab} value={tab}>
            {t(`sourceTabs.${tab}`)}
          </TabsTrigger>
        ))}
      </TabsList>
      {TOOLS_TABS.map((tab) => (
        <TabsContent key={tab} value={tab}>
          {panes[tab]}
        </TabsContent>
      ))}
    </Tabs>
  );
}
