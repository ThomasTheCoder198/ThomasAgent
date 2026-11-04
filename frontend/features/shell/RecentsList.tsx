"use client";

import { useLocale } from "next-intl";
import { useEffect, useMemo, useState } from "react";

import { LineDots } from "@/components/LineDots";
import { ListStates } from "@/components/ListStates";
import { Skeleton } from "@/components/ui/Skeleton";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";
import { cn } from "@/lib/cn";

import { NavLink } from "./NavLink";
import {
  fetchRecentsPage,
  mergeRecents,
  RECENT_UPDATED_EVENT,
  withAnnounced,
  type RecentItem,
} from "./recents";
import { rowLink } from "./sidebar-style";

type Props = {
  recents: RecentItem[];
  labels: { recents: string; recentsEmpty: string; recentsRetention: string; untitled: string };
  activeHref: string;
  /** The org the rows belong to and the cursor of the page after `recents`; without both the list does not load more. */
  orgId?: string;
  next?: string | null;
};

const getId = (item: RecentItem) => item.id;

/** The server's Recent rows plus the conversations the chat surface announced since the page was drawn. */
export function RecentsList(props: Props) {
  // A new org or a new first page from the server starts the list over from that page.
  const key = `${props.orgId ?? ""}:${props.recents.map(getId).join(",")}`;
  return <RecentsRows key={key} {...props} />;
}

function RecentsRows({ recents, labels, activeHref, orgId, next = null }: Props) {
  const locale = useLocale() as Locale;
  const fetchPage = useMemo(() => fetchRecentsPage(orgId ?? "", locale), [orgId, locale]);
  const list = useCursorList(fetchPage, {
    limit: PAGE_SIZE.recents,
    getId,
    initial: { items: recents, page: { cursor: orgId ? next : null, limit: PAGE_SIZE.recents } },
  });
  const [announced, setAnnounced] = useState<RecentItem[]>([]);
  useEffect(() => {
    const onUpdated = (event: Event) =>
      setAnnounced((current) => withAnnounced(current, (event as CustomEvent<RecentItem>).detail));
    window.addEventListener(RECENT_UPDATED_EVENT, onUpdated);
    return () => window.removeEventListener(RECENT_UPDATED_EVENT, onUpdated);
  }, []);
  const rows = mergeRecents(list.items, announced);
  return (
    <>
      <h2 className="text-muted-foreground px-3 pt-6 pb-2 text-[0.8125rem] font-medium">{labels.recents}</h2>
      <ul className="scroll-quiet flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {rows.length === 0 && (
          <li className="text-muted-foreground px-3 text-[0.8125rem] leading-snug">{labels.recentsEmpty}</li>
        )}
        {rows.map((r) => {
          const href = `/chat/${r.id}`;
          const title = r.title.trim() || labels.untitled;
          return (
            <li key={r.id}>
              <NavLink
                href={href}
                match="exact"
                serverPath={activeHref}
                className={cn(rowLink, "grid grid-cols-[1fr_auto] gap-2 px-3")}
              >
                <span className={cn("truncate", !r.title.trim() && "text-muted-foreground")} title={title}>
                  {title}
                </span>
                <LineDots lines={r.lines} />
              </NavLink>
            </li>
          );
        })}
        <li>
          <ListStates
            status={list.status}
            count={rows.length}
            requestId={list.requestId}
            onRetry={list.retry}
            sentinelRef={list.sentinelRef}
            skeleton={<Skeleton className="mx-3 h-8" />}
          />
        </li>
      </ul>
      <p className="text-muted-foreground px-3 pt-2 text-xs leading-snug">{labels.recentsRetention}</p>
    </>
  );
}
