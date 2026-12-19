"use client";

import { useLocale } from "next-intl";
import { useEffect, useMemo, useState } from "react";

import { ListStates } from "@/components/ListStates";
import { Skeleton } from "@/components/ui/Skeleton";
import { useLiveOrgId } from "@/features/orgs/useLiveOrgId";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";

import { RecentRow } from "./RecentRow";
import {
  fetchRecentsPage,
  mergeRecents,
  RECENT_UPDATED_EVENT,
  withAnnounced,
  type RecentItem,
} from "./recents";

type Labels = { recents: string; recentsEmpty: string; recentsRetention: string; untitled: string };

type Props = {
  recents: RecentItem[];
  labels: Labels;
  activeHref: string;
  /** The signed-in user: a row someone else created carries a quiet creator label. */
  viewerId?: string;
  /** The org the rows belong to and the cursor of the page after `recents`; without both the list does not load more. */
  orgId?: string;
  next?: string | null;
  /** The orgs the server listed; the live org in the URL must be one of these or one the switcher has seen. */
  orgIds?: readonly string[];
};

const getId = (item: RecentItem) => item.id;
const NO_ORG_IDS: readonly string[] = [];

/**
 * The workspace layout stays mounted when the operator switches org, so the server's rows go stale. The list
 * follows the live org: the server's first page while it is still that org's, otherwise a fresh fetch.
 */
function useLiveRecents({ recents, orgId, next, orgIds }: Props) {
  const liveOrgId = useLiveOrgId(orgIds ?? NO_ORG_IDS, orgId ?? null) ?? undefined;
  const serverKey = `${orgId}:${recents.map(getId).join(",")}`;
  // Once the operator has left the server's org, its rows are no longer current even on the way back.
  const [leftKey, setLeftKey] = useState<string | null>(null);
  const moved = liveOrgId !== orgId;
  if (moved && leftKey !== serverKey) setLeftKey(serverKey);
  if (moved || leftKey === serverKey)
    return { key: `live:${liveOrgId}`, orgId: liveOrgId, initial: undefined };
  return { key: `server:${serverKey}`, orgId, initial: { recents, next: next ?? null } };
}

/** The server's Recent rows plus the conversations the chat surface announced since the page was drawn. */
export function RecentsList(props: Props) {
  const live = useLiveRecents(props);
  return (
    <>
      <h2 className="text-muted-foreground text-caption px-3 pt-6 pb-2 font-medium">
        {props.labels.recents}
      </h2>
      <RecentsRows
        key={live.key}
        orgId={live.orgId}
        initial={live.initial}
        viewerId={props.viewerId}
        labels={props.labels}
        activeHref={props.activeHref}
      />
    </>
  );
}

type RowsProps = {
  orgId: string | undefined;
  /** The server's first page; absent, the list fetches page one itself. */
  initial: { recents: RecentItem[]; next: string | null } | undefined;
  viewerId: string | undefined;
  labels: Labels;
  activeHref: string;
};

function RecentsRows({ orgId, initial, viewerId, labels, activeHref }: RowsProps) {
  const locale = useLocale() as Locale;
  const fetchPage = useMemo(() => fetchRecentsPage(orgId ?? "", locale), [orgId, locale]);
  const list = useCursorList(fetchPage, {
    limit: PAGE_SIZE.recents,
    getId,
    enabled: Boolean(orgId),
    initial:
      initial || !orgId
        ? {
            items: initial?.recents ?? [],
            page: { cursor: orgId ? (initial?.next ?? null) : null, limit: PAGE_SIZE.recents },
          }
        : undefined,
  });
  const [announced, setAnnounced] = useState<RecentItem[]>([]);
  useEffect(() => {
    const onUpdated = (event: Event) =>
      setAnnounced((current) => withAnnounced(current, (event as CustomEvent<RecentItem>).detail));
    window.addEventListener(RECENT_UPDATED_EVENT, onUpdated);
    return () => window.removeEventListener(RECENT_UPDATED_EVENT, onUpdated);
  }, []);
  // A deleted row leaves at once; the id filter also keeps it away if a later page or an announcement brings it back.
  const [removed, setRemoved] = useState<ReadonlySet<string>>(new Set());
  const rows = mergeRecents(list.items, announced).filter((r) => !removed.has(r.id));
  return (
    <>
      <ul className="scroll-quiet flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {rows.length === 0 && list.status !== "loading" && (
          <li className="text-muted-foreground text-caption px-3 leading-snug">{labels.recentsEmpty}</li>
        )}
        {rows.map((r) => (
          <RecentRow
            key={r.id}
            item={r}
            title={r.title.trim() || labels.untitled}
            activeHref={activeHref}
            viewerId={viewerId}
            orgId={orgId}
            onDeleted={(id) => setRemoved((current) => new Set(current).add(id))}
          />
        ))}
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
