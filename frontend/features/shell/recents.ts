import type { ToolLine } from "@/components/lines";

export type RecentItem = { id: string; title: string; lines: ToolLine[] };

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
