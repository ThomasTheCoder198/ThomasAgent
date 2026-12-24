import { useTranslations } from "next-intl";
import { Breadcrumb } from "@/features/shell/Breadcrumb";
import type { ReactNode } from "react";

import { PageHeader } from "@/features/shell/PageHeader";
import { TOOLS_ROUTE, toolsTabHref, type ToolsTab } from "../contract";

export function DetailHeader({
  title,
  body,
  actions,
  tab,
}: {
  title: string;
  body: string;
  actions: ReactNode;
  tab: ToolsTab;
}) {
  const t = useTranslations("tools");
  return (
    <div className="[&>header]:pt-2">
      <div className="mx-auto w-full max-w-5xl px-4 pt-6 md:px-6 md:pt-10 lg:px-8">
        <Breadcrumb
          items={[
            { href: TOOLS_ROUTE, label: t("title") },
            { href: toolsTabHref(tab), label: t(`sourceTabs.${tab}`) },
          ]}
        />
      </div>
      <PageHeader title={title} body={body} actions={actions} />
    </div>
  );
}
