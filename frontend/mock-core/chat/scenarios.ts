import type { ChatMessage } from "../../features/chat/contract.ts";

/**
 * A question containing one of these markers makes the fake core play that scenario instead of the plain refund run,
 * so e2e can reach states a real model only produces by accident. Real core has no such markers.
 */
export const SCENARIO = {
  /** The run fails with a streamed `error` part (`RUN_DEADLINE_EXCEEDED`). */
  failure: "[mock:error]",
  /** The run starts with a compaction notice. */
  compaction: "[mock:compact]",
} as const;

/** Earlier turns the compaction scenario claims to have summarized. */
export const COMPACTED_TURNS = 6;
export const FAILURE_CODE = "RUN_DEADLINE_EXCEEDED";

export function scenarioOf(message: ChatMessage): keyof typeof SCENARIO | undefined {
  const text = message.parts.flatMap((p) => (p.type === "text" ? [p.text] : [])).join(" ");
  const found = Object.entries(SCENARIO).find(([, marker]) => text.includes(marker));
  return found?.[0] as keyof typeof SCENARIO | undefined;
}
