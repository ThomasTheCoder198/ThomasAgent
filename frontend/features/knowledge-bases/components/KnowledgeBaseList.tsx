"use client";

import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useMemo } from "react";

import { ListStates } from "@/components/ListStates";
import { Badge } from "@/components/ui/Badge";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";
import type { KnowledgeBase } from "@/lib/ragx/types";

import { listKnowledgeBasesPage } from "../api";
import { kbPage } from "../contract";

const getId = (kb: KnowledgeBase) => kb.id;

/**
 * Ruled rows, no cards: the name leads, then the file count and the embedding model as mono data. The server
 * renders the first 20; the rest load as the page scrolls.
 */
export function KnowledgeBaseList({
  orgId,
  items,
  next,
}: {
  orgId: string;
  items: KnowledgeBase[];
  next: string | null;
}) {
  const t = useTranslations("kb");
  const locale = useLocale() as Locale;
  const fetchPage = useMemo(() => listKnowledgeBasesPage(orgId, locale), [orgId, locale]);
  const list = useCursorList(fetchPage, {
    limit: PAGE_SIZE.knowledgeBases,
    getId,
    initial: { items, page: { cursor: next, limit: PAGE_SIZE.knowledgeBases } },
  });
  return (
    <>
      <ul aria-label={t("listLabel")} className="border-border border-t text-sm">
        {list.items.map((kb) => (
          <li key={kb.id}>
            <Link
              href={kbPage(orgId, kb.id)}
              className="border-border hover:bg-accent grid min-h-14 items-center gap-x-6 gap-y-1 border-b px-3 py-3 transition-colors max-md:min-h-11 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,14rem)]"
            >
              <span className="flex min-w-0 items-center gap-2">
                <span className="truncate text-[0.9375rem] font-semibold" title={kb.name}>
                  {kb.name}
                </span>
                {kb.isDefault && <Badge variant="outline">{t("default")}</Badge>}
              </span>
              <span className="tabular text-muted-foreground text-xs">
                {t("files", { count: kb.fileCount })}
              </span>
              <span className="tabular text-muted-foreground truncate text-xs">
                {kb.embeddingModel} · {kb.embeddingDims}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      <ListStates
        status={list.status}
        count={list.items.length}
        requestId={list.requestId}
        onRetry={list.retry}
        sentinelRef={list.sentinelRef}
        skeleton={<Skeleton className="h-14 w-full" />}
      />
    </>
  );
}
