import { isToolUIPart } from "ai";

import { ErrorCode } from "@/lib/errors/codes.gen";

import { APPROVAL_REASON, type ChatMessage } from "./contract";

/**
 * A decision core refuses because the approval is no longer open (answered elsewhere, expired, stopped or replaced) or
 * never existed in this org: the sign on screen is stale, so the thread is read again instead of retried.
 */
export const STALE_APPROVAL_CODES: ReadonlySet<string> = new Set([
  ErrorCode.TOOL_APPROVAL_CLOSED,
  ErrorCode.TOOL_APPROVAL_NOT_FOUND,
]);

/**
 * Mirrors what core does in `BeginRun` (R5) when a new message arrives: every sign still waiting for an answer is
 * closed as superseded. Doing it here too means a sign outside the last assistant message can never be clicked into
 * a no-op. Returns the same array when nothing was pending, so callers can skip the state update.
 */
export function supersedePendingApprovals(messages: ChatMessage[]): ChatMessage[] {
  let changed = false;
  const next = messages.map((message) => {
    if (!message.parts.some((part) => isToolUIPart(part) && part.state === "approval-requested"))
      return message;
    changed = true;
    return {
      ...message,
      parts: message.parts.map((part) =>
        isToolUIPart(part) && part.state === "approval-requested"
          ? {
              ...part,
              state: "output-denied" as const,
              approval: { ...part.approval, approved: false as const, reason: APPROVAL_REASON.superseded },
            }
          : part,
      ),
    } as ChatMessage;
  });
  return changed ? next : messages;
}
