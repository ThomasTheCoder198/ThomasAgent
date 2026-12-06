import { isToolLine, type ToolLine } from "@/components/lines";
import type { ConversationSummary } from "@/features/chat/contract";
import { viewOnlyOf, type ViewOnly } from "@/features/chat/view-only";
import type { Locale } from "@/i18n/config";
import { apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";

/**
 * One row of the sidebar. `source` and `createdBy` come from core's list, which is scoped by the viewer's permissions;
 * a row announced by the chat surface has neither, because the viewer just made it.
 */
export type RecentItem = {
  id: string;
  title: string;
  lines: ToolLine[];
  source?: ConversationSummary["source"];
  createdBy?: ConversationSummary["createdBy"];
};

/** The one place a wire summary becomes a sidebar row, for the server's first page and every page after it. */
export function toRecentItem(c: ConversationSummary): RecentItem {
  return {
    id: c.id,
    title: c.title,
    lines: c.lines.filter(isToolLine),
    source: c.source,
    createdBy: c.createdBy,
  };
}

/** Who made a row the viewer cannot write to; undefined for the viewer's own conversation. */
export function recentCreator(item: RecentItem, viewerId: string): ViewOnly | undefined {
  if (!item.source) return undefined;
  return viewOnlyOf({ source: item.source, createdBy: item.createdBy ?? null }, viewerId);
}

/**
 * The sidebar's Recent list is drawn on the server, before a new conversation has its title. The chat surface tells it
 * about the conversation once core has named it, so the list updates without a navigation or a server refresh (which
 * would re-render the page and drop a run that is still going).
 */
export const RECENT_UPDATED_EVENT = "thomas:recent-updated";

export function announceRecent(item: RecentItem) {
  window.dispatchEvent(new CustomEvent<RecentItem>(RECENT_UPDATED_EVENT, { detail: item }));
}

/** Announced conversations first, newest first; a conversation the server list already has keeps the server's row. */
export function mergeRecents(server: RecentItem[], announced: RecentItem[]): RecentItem[] {
  const known = new Set(server.map((r) => r.id));
  return [...announced.filter((r) => !known.has(r.id)), ...server];
}

/** The announced list after one more arrives: one row per conversation, the latest announcement first. */
export function withAnnounced(announced: RecentItem[], item: RecentItem): RecentItem[] {
  return [item, ...announced.filter((r) => r.id !== item.id)];
}

/** One page of the org's conversations for the sidebar (core pages 30 by default; the sidebar asks for its own size). */
export const fetchRecentsPage =
  (orgId: string, locale: Locale): FetchPage<RecentItem> =>
  async (cursor, limit, _q, signal) => {
    const path = `/api/v1/orgs/${encodeURIComponent(orgId)}/conversations?${pageQuery(limit, cursor)}`;
    const { data, page } = await apiFetchPage<ConversationSummary[]>(path, { locale, signal });
    return { data: data.map(toRecentItem), page };
  };
