"use client";

import { useLocale, useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";

import { LineDots } from "@/components/LineDots";
import { ListStates } from "@/components/ListStates";
import { SegmentedChoice } from "@/components/ui/SegmentedChoice";
import { Skeleton } from "@/components/ui/Skeleton";
import { useLiveOrgId } from "@/features/orgs/useLiveOrgId";
import { useCursorList } from "@/hooks/useCursorList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";
import { cn } from "@/lib/cn";
import { useCan } from "@/lib/permissions/useCan";

import { NavLink } from "./NavLink";
import {
  fetchRecentsPage,
  mergeRecents,
  RECENT_UPDATED_EVENT,
  withAnnounced,
  type RecentItem,
  type RecentOwner,
} from "./recents";
import { rowLink } from "./sidebar-style";

type Labels = { recents: string; recentsEmpty: string; recentsRetention: string; untitled: string };

type Props = {
  recents: RecentItem[];
  labels: Labels;
  activeHref: string;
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
  // Core refuses `owner=all` without `conversations.read`, so the control (and the wider list) exists only with it.
  const canViewAll = useCan("conversations.read");
  const [chosen, setChosen] = useState<RecentOwner>("me");
  const owner = canViewAll ? chosen : "me";
  return (
    <>
      <h2 className="text-muted-foreground text-caption px-3 pt-6 pb-2 font-medium">
        {props.labels.recents}
      </h2>
      {canViewAll && <OwnerChoice value={owner} onChange={setChosen} />}
      <RecentsRows
        // The server's first page is the viewer's own conversations; "all" always fetches its own first page.
        key={`${live.key}:${owner}`}
        orgId={live.orgId}
        initial={owner === "me" ? live.initial : undefined}
        owner={owner}
        labels={props.labels}
        activeHref={props.activeHref}
      />
    </>
  );
}

function OwnerChoice({ value, onChange }: { value: RecentOwner; onChange: (value: RecentOwner) => void }) {
  const t = useTranslations("shell");
  return (
    <SegmentedChoice
      legend={t("recentsScope")}
      hideLegend
      className="px-3 pb-2"
      value={value}
      onChange={onChange}
      options={[
        { value: "me", label: t("recentsMine") },
        { value: "all", label: t("recentsAll") },
      ]}
    />
  );
}

type RowsProps = {
  orgId: string | undefined;
  /** The server's first page; absent, the list fetches page one itself. */
  initial: { recents: RecentItem[]; next: string | null } | undefined;
  owner: RecentOwner;
  labels: Labels;
  activeHref: string;
};

function RecentsRows({ orgId, initial, owner, labels, activeHref }: RowsProps) {
  const locale = useLocale() as Locale;
  const fetchPage = useMemo(() => fetchRecentsPage(orgId ?? "", locale, owner), [orgId, locale, owner]);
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
  const rows = mergeRecents(list.items, announced);
  return (
    <>
      <ul className="scroll-quiet flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto">
        {rows.length === 0 && list.status !== "loading" && (
          <li className="text-muted-foreground text-caption px-3 leading-snug">{labels.recentsEmpty}</li>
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
