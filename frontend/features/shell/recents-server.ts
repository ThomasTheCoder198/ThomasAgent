import "server-only";

import { isToolLine } from "@/components/lines";
import { CHAT_PATHS, type ConversationSummary } from "@/features/chat/contract";
import { ApiError } from "@/lib/api/client";
import { serverFetchPage } from "@/lib/api/server";
import { PAGE_SIZE, pageQuery } from "@/lib/pagination";

import type { RecentItem } from "./recents";

/** The sidebar's first page of conversations and the cursor of the rest; a failed call is an empty list (the sidebar is decoration). */
export async function listRecentsPage(
  orgId: string,
): Promise<{ recents: RecentItem[]; next: string | null }> {
  try {
    const { data, page } = await serverFetchPage<ConversationSummary[]>(
      `${CHAT_PATHS.conversations(orgId)}?${pageQuery(PAGE_SIZE.recents, null)}`,
    );
    return {
      recents: data.map((c) => ({ id: c.id, title: c.title, lines: c.lines.filter(isToolLine) })),
      next: page.cursor,
    };
  } catch (err) {
    if (err instanceof ApiError) return { recents: [], next: null };
    throw err;
  }
}
