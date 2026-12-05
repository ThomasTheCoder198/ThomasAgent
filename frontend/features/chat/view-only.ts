import type { ConversationDetail } from "./contract";

/**
 * Why the viewer cannot write to a conversation. Only the creator chats in it (the admin included); a widget or MCP
 * conversation has no member as creator, so nobody does from the app.
 */
export type ViewOnly =
  { kind: "member"; name: string } | { kind: "widget" } | { kind: "mcp" } | { kind: "unknown" };

/** undefined = the viewer's own conversation (or a new chat), which is writable. */
export function viewOnlyOf(
  conversation: Pick<ConversationDetail, "createdBy" | "source"> | null,
  viewerId: string,
): ViewOnly | undefined {
  if (!conversation) return undefined;
  const { createdBy, source } = conversation;
  if (createdBy?.userId === viewerId) return undefined;
  if (createdBy) {
    // A member made through the runbook can have an empty display name: say "someone else" rather than a blank.
    const name = createdBy.displayName.trim();
    return name ? { kind: "member", name } : { kind: "unknown" };
  }
  if (source === "widget") return { kind: "widget" };
  if (source === "mcp") return { kind: "mcp" };
  return { kind: "unknown" };
}
