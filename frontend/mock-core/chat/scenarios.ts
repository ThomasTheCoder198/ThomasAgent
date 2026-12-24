import type { ChatMessage } from "../../features/chat/contract.ts";
import { ErrorCode } from "../../lib/errors/codes.gen.ts";

/**
 * A question containing one of these markers makes the fake core play that scenario instead of the plain refund run,
 * so e2e can reach states a real model only produces by accident. Real core has no such markers.
 */
export const SCENARIO = {
  mcp: "[mock:mcp]",
  mcpUnavailable: "[mock:mcp-unavailable]",
  externalSources: "[mock:external-sources]",
  composioUnavailable: "[mock:composio-unavailable]",
  widgets: "[mock:widgets]",
  connectRefresh: "[mock:connect-refresh]",
  /** The run fails with a streamed `error` part (`RUN_DEADLINE_EXCEEDED`). */
  failure: "[mock:error]",
  /** The run starts with a compaction notice. */
  compaction: "[mock:compact]",
  /** Today's spend hits the daily cap (once per reset): the send is refused with `BUDGET_DAILY_EXCEEDED` (D1). */
  budgetDaily: "[mock:budget-daily]",
  /** The run ends at its per-run cost cap with a streamed `RUN_BUDGET_EXCEEDED` error part (D2). */
  runCap: "[mock:run-cap]",
  /** The run answers normally, but its Inspector record has a rewritten search and a model call with no price. */
  unpriced: "[mock:unpriced]",
  /** The flagged answer is followed by a regenerated version (M6 measure 4). */
  regenerate: "[mock:regenerate]",
} as const;

/** Earlier turns the compaction scenario claims to have summarized. */
export const COMPACTED_TURNS = 6;
export const FAILURE_CODE = ErrorCode.RUN_DEADLINE_EXCEEDED;
export const RUN_CAP_CODE = ErrorCode.RUN_BUDGET_EXCEEDED;

/** The streamed error code a failing scenario ends with; undefined for the scenarios that answer normally. */
export function failureCodeOf(scenario: keyof typeof SCENARIO | undefined): string | undefined {
  if (scenario === "failure") return FAILURE_CODE;
  return scenario === "runCap" ? RUN_CAP_CODE : undefined;
}

export function scenarioOf(message: ChatMessage): keyof typeof SCENARIO | undefined {
  const text = message.parts.flatMap((p) => (p.type === "text" ? [p.text] : [])).join(" ");
  const found = Object.entries(SCENARIO).find(([, marker]) => text.includes(marker));
  return found?.[0] as keyof typeof SCENARIO | undefined;
}
