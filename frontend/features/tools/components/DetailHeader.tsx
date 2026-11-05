import { useTranslations } from "next-intl";
import { Breadcrumb } from "@/features/shell/Breadcrumb";
import type { ToolsTab } from "../contract";
import type { ReactNode } from "react";

import { PageHeader } from "@/features/shell/PageHeader";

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
            { href: "/tools", label: t("title") },
            { href: `/tools?tab=${tab}`, label: t(`sourceTabs.${tab}`) },
          ]}
        />
      </div>
      <PageHeader title={title} body={body} actions={actions} />
    </div>
  );
}
