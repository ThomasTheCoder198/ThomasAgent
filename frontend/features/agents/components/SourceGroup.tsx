"use client";

import { useLocale, useTranslations } from "next-intl";
import Link from "next/link";
import { useState } from "react";
import { lineBg } from "@/components/lines";
import { Pager, pagerKeyHandler } from "@/components/Pager";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Skeleton } from "@/components/ui/Skeleton";
import { usePagedList, type PagedList } from "@/hooks/usePagedList";
import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";
import { cn } from "@/lib/cn";
import { AGENT_SOURCES_PAGE_SIZE, AGENT_SOURCE_ROW_MIN_HEIGHT_PX, type AgentSourceScope } from "../contract";
import { EMPTY_SOURCE_COUNTS, getSourceOptions, type SourceCounts } from "../source-options";
import { toolsTabHref } from "@/features/tools/contract";
import { SOURCE_TAB, sourceOptionRow, type AgentSource, type SourceLine } from "../tool-source";
import { AgentSourceRow } from "./AgentSourceRow";

const groupTitle = { app: "appsTitle", mcp: "mcpTitle", cmp: "composioTitle" } as const;
const groupAdd = { app: "addApp", mcp: "addMcp", cmp: "addComposio" } as const;
const groupEmpty = { app: "appsEmpty", mcp: "mcpEmpty", cmp: "composioEmpty" } as const;
const groupFailed = { app: "appsLoadFailed", mcp: "mcpLoadFailed", cmp: "composioLoadFailed" } as const;

type Props = {
  orgId: string;
  agentId: string;
  line: SourceLine;
  q: string;
  scope: AgentSourceScope;
  pinned: AgentSource[];
  isOn: (id: string) => boolean;
  isChanged: (id: string) => boolean;
  saving: boolean;
  onToggle: (id: string) => void;
  onPage: (line: SourceLine, rows: AgentSource[], counts: SourceCounts) => void;
};

export function SourceGroup({
  orgId,
  agentId,
  line,
  q,
  scope,
  pinned,
  isOn,
  isChanged,
  saving,
  onToggle,
  onPage,
}: Props) {
  const t = useTranslations("agents");
  const tp = useTranslations("pager");
  const locale = useLocale() as Locale;
  const [counts, setCounts] = useState<SourceCounts>(EMPTY_SOURCE_COUNTS);
  const [requestId, setRequestId] = useState<string>();
  const list = usePagedList<AgentSource>(async (cursor, signal) => {
    try {
      const result = await getSourceOptions(orgId, agentId, line, q, scope, cursor, locale, signal);
      const rows = result.data.map(sourceOptionRow);
      if (!signal.aborted) {
        setCounts(result.counts);
        onPage(line, rows, result.counts);
      }
      return { items: rows, next: result.page.cursor };
    } catch (error) {
      if (!signal.aborted) setRequestId(error instanceof ApiError ? error.requestId : undefined);
      throw error;
    }
  });
  const filtering = q.trim() !== "" || scope !== "all";
  if (!list.loading && !list.failed && filtering && list.items.length === 0 && pinned.length === 0)
    return null;
  const total = scope === "on" ? counts.enabled : scope === "attention" ? counts.attention : counts.all;
  const pages = Math.max(1, Math.ceil(total / AGENT_SOURCES_PAGE_SIZE));
  const pager = {
    canPrev: list.canPrev,
    canNext: list.canNext,
    onPrev: list.prev,
    onNext: list.next,
    loading: list.loading,
  };
  const rows = [
    ...pinned,
    ...list.items.filter((row) => !pinned.some((pin) => pin.sourceId === row.sourceId)),
  ];
  return (
    <section
      aria-labelledby={`sources-${line}`}
      aria-busy={list.loading}
      className="flex min-w-0 flex-col gap-2"
      onKeyDown={pagerKeyHandler(pager)}
    >
      <div className="flex min-w-0 items-baseline justify-between gap-3">
        <h3 id={`sources-${line}`} className="flex items-center gap-2 text-sm font-semibold">
          <span aria-hidden className={cn("size-2 shrink-0 self-center rounded-full", lineBg[line])} />
          {t(groupTitle[line])}
        </h3>
        {counts.all > 0 && (
          <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
            {t("sourcesOnCount", { on: counts.enabled, total: counts.all })}
          </span>
        )}
      </div>
      <SourceGroupBody
        line={line}
        list={list}
        rows={rows}
        requestId={requestId}
        isOn={isOn}
        isChanged={isChanged}
        saving={saving}
        onToggle={onToggle}
      />
      <Pager
        page={list.page}
        label={tp("pageOf", { page: list.page, total: pages })}
        className="pt-1"
        {...pager}
      />
    </section>
  );
}

function SourceGroupBody({
  line,
  list,
  rows,
  requestId,
  isOn,
  isChanged,
  saving,
  onToggle,
}: Pick<Props, "line" | "isOn" | "isChanged" | "saving" | "onToggle"> & {
  list: PagedList<AgentSource>;
  rows: AgentSource[];
  requestId?: string;
}) {
  const t = useTranslations("agents");
  const common = useTranslations("common");
  return (
    <div
      className="min-w-0"
      style={{
        minHeight:
          list.canPrev || list.canNext
            ? AGENT_SOURCES_PAGE_SIZE * AGENT_SOURCE_ROW_MIN_HEIGHT_PX + 1
            : undefined,
      }}
    >
      {list.failed ? (
        <div className="flex flex-col items-start gap-2">
          <InlineAlert title={t(groupFailed[line])}>
            {requestId && (
              <p className="tabular text-muted-foreground text-xs break-all">
                {common("requestIdLabel")}: {requestId}
              </p>
            )}
          </InlineAlert>
          <Button variant="outline" size="sm" onClick={list.retry}>
            {common("retry")}
          </Button>
        </div>
      ) : list.loading && rows.length === 0 ? (
        <ul className="border-divider divide-divider divide-y border-t" aria-label={t(groupTitle[line])}>
          {Array.from({ length: AGENT_SOURCES_PAGE_SIZE }, (_, i) => (
            <li
              key={i}
              className="flex items-center gap-2 py-2"
              style={{ height: AGENT_SOURCE_ROW_MIN_HEIGHT_PX }}
            >
              <div className="flex flex-1 flex-col gap-2">
                <Skeleton className="h-4 w-40" />
                <Skeleton className="h-3 w-56 max-w-full" />
              </div>
              <Skeleton className="h-5 w-9" />
            </li>
          ))}
        </ul>
      ) : rows.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {t(groupEmpty[line])}{" "}
          <Link href={toolsTabHref(SOURCE_TAB[line])} className="text-link font-medium">
            {t(groupAdd[line])}
          </Link>
        </p>
      ) : (
        <ul className={cn("border-divider divide-divider divide-y border-t", list.loading && "opacity-60")}>
          {rows.map((source) => (
            <AgentSourceRow
              key={source.sourceId}
              source={source}
              checked={isOn(source.sourceId)}
              changed={isChanged(source.sourceId)}
              disabled={saving || list.loading || Boolean(source.disabled)}
              onToggle={() => onToggle(source.sourceId)}
            />
          ))}
        </ul>
      )}
    </div>
  );
}
