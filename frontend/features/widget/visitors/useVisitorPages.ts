"use client";

import { useLocale } from "next-intl";
import { useState } from "react";

import type { Locale } from "@/i18n/config";
import type { WidgetVisitor } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { listVisitors, type VisitorPage } from "../api";
import { useRemote, type Remote } from "./useConversations";

export type VisitorPages =
  | { status: "loading" }
  | { status: "failed"; message: string; requestId?: string }
  | { status: "ready"; items: WidgetVisitor[]; nextCursor: string | null; loadingMore: boolean };

/** Pages after the first; they belong to the first page they followed, so a reload makes them fall away. */
type More = { after: VisitorPage; items: WidgetVisitor[]; nextCursor: string | null; loading: boolean };

function viewOf(first: Remote<VisitorPage>, more: More | null, erased: ReadonlySet<string>): VisitorPages {
  if (first.status !== "ready") return first;
  const tail = more?.after === first.data ? more : null;
  return {
    status: "ready",
    items: [...first.data.items, ...(tail?.items ?? [])].filter((v) => !erased.has(v.id)),
    nextCursor: tail ? tail.nextCursor : first.data.nextCursor,
    loadingMore: tail?.loading ?? false,
  };
}

/** Cursor-paged visitors: the first page loads on mount, `more` appends the next, `reload` starts over. */
export function useVisitorPages(orgId: string, agentId: string) {
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const first = useRemote((l) => listVisitors(orgId, agentId, l), `${orgId}/${agentId}`);
  const [more, setMore] = useState<More | null>(null);
  const [erased, setErased] = useState<ReadonlySet<string>>(new Set());
  const state = viewOf(first.state, more, erased);

  async function loadMore() {
    if (first.state.status !== "ready" || state.status !== "ready") return;
    if (!state.nextCursor || state.loadingMore) return;
    const after = first.state.data;
    const items = more?.after === after ? more.items : [];
    setMore({ after, items, nextCursor: state.nextCursor, loading: true });
    try {
      const page = await listVisitors(orgId, agentId, locale, state.nextCursor);
      setMore({ after, items: [...items, ...page.items], nextCursor: page.nextCursor, loading: false });
    } catch (err) {
      setMore({ after, items, nextCursor: state.nextCursor, loading: false });
      notify.error(err);
    }
  }

  return {
    state,
    more: () => void loadMore(),
    reload: first.reload,
    remove: (id: string) => setErased((s) => new Set(s).add(id)),
  };
}
