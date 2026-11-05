"use client";

import { useTranslations } from "next-intl";

import { Skeleton } from "@/components/ui/Skeleton";
import type { PageSource } from "@/hooks/usePagedList";
import type { AppTool } from "@/lib/core/types";
import { PagedList } from "./PagedList";
import { ToolRow } from "./ToolRow";

type Props = {
  orgId: string;
  source: PageSource<AppTool>;
  /** Shown when the source has no tools. */
  empty: string;
};

/** One page of tool rows (5 per page) from any tool sub-resource: an App, an MCP server or Composio. */
export function ToolList({ orgId, source, empty }: Props) {
  const t = useTranslations("tools");
  return (
    <PagedList
      label={t("title")}
      source={source}
      getId={(tool) => tool.id}
      skeleton={<Skeleton className="h-16 w-full" />}
      empty={<p className="text-muted-foreground py-6">{empty}</p>}
      row={(tool) => <ToolRow orgId={orgId} tool={tool} />}
    />
  );
}
