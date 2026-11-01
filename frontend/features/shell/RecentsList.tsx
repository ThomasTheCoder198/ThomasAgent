"use client";

import { useEffect, useState } from "react";

import { LineDots } from "@/components/LineDots";
import { cn } from "@/lib/cn";

import { NavLink } from "./NavLink";
import { mergeRecents, RECENT_UPDATED_EVENT, withAnnounced, type RecentItem } from "./recents";
import { rowLink } from "./sidebar-style";

type Props = {
  recents: RecentItem[];
  labels: { recents: string; recentsEmpty: string; recentsRetention: string; untitled: string };
  activeHref: string;
};

/** The server's Recent rows plus the conversations the chat surface announced since the page was drawn. */
export function RecentsList({ recents, labels, activeHref }: Props) {
  const [announced, setAnnounced] = useState<RecentItem[]>([]);
  useEffect(() => {
    const onUpdated = (event: Event) =>
      setAnnounced((current) => withAnnounced(current, (event as CustomEvent<RecentItem>).detail));
    window.addEventListener(RECENT_UPDATED_EVENT, onUpdated);
    return () => window.removeEventListener(RECENT_UPDATED_EVENT, onUpdated);
  }, []);
  const rows = mergeRecents(recents, announced);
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
      </ul>
      <p className="text-muted-foreground px-3 pt-2 text-xs leading-snug">{labels.recentsRetention}</p>
    </>
  );
}
