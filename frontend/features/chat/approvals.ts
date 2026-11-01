import { isToolUIPart } from "ai";

import { ErrorCode } from "@/lib/errors/codes.gen";

import { APPROVAL_REASON, type ChatMessage } from "./contract";

/**
 * A decision core refuses because the approval is no longer open (answered elsewhere, expired, stopped or replaced) or
 * never existed in this org, or a parked Stop refused as inactive (a missing run is re-coded to it by the Stop): read the thread again.
 */
export const STALE_APPROVAL_CODES: ReadonlySet<string> = new Set([
  ErrorCode.TOOL_APPROVAL_CLOSED,
  ErrorCode.TOOL_APPROVAL_NOT_FOUND,
  ErrorCode.RUN_NOT_ACTIVE,
]);

/**
 * Stop is idempotent: core answers 202 with the run's stored status. For a parked run only `cancelled` means this Stop
 * did it; a run another tab already answered (`resumed`), or that ended, was settled elsewhere and the sign here is stale.
 */
const SETTLED_BEFORE_STOP: ReadonlySet<string> = new Set(["resumed", "completed", "failed"]);

export const stoppedElsewhere = (status: string): boolean => SETTLED_BEFORE_STOP.has(status);

/**
 * Mirrors core closing pending signs on Stop or a new message (R4, R5). Closing them locally prevents a stale sign
 * from accepting another decision while the saved state catches up. Returns the same array when nothing was pending.
 */
export function closePendingApprovals(
  messages: ChatMessage[],
  reason: typeof APPROVAL_REASON.superseded | typeof APPROVAL_REASON.stopped,
): ChatMessage[] {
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
              approval: { ...part.approval, approved: false as const, reason },
            }
          : part,
      ),
    } as ChatMessage;
  });
  return changed ? next : messages;
}

export function supersedePendingApprovals(messages: ChatMessage[]): ChatMessage[] {
  return closePendingApprovals(messages, APPROVAL_REASON.superseded);
}
