import { isToolLine, type ToolLine } from "@/components/lines";
import type { Locale } from "@/i18n/config";
import { apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";

export type RecentItem = { id: string; title: string; lines: ToolLine[] };

/** Whose conversations the list shows: the viewer's own (default), or the org's, which needs `conversations.read`. */
export type RecentOwner = "me" | "all";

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
  (orgId: string, locale: Locale, owner: RecentOwner = "me"): FetchPage<RecentItem> =>
  async (cursor, limit, _q, signal) => {
    const path = `/api/v1/orgs/${encodeURIComponent(orgId)}/conversations?${pageQuery(limit, cursor)}${owner === "all" ? "&owner=all" : ""}`;
    const { data, page } = await apiFetchPage<{ id: string; title: string; lines: string[] }[]>(path, {
      locale,
      signal,
    });
    return { data: data.map((c) => ({ id: c.id, title: c.title, lines: c.lines.filter(isToolLine) })), page };
  };
