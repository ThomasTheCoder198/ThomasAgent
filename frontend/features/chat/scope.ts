import type { Agent } from "@/lib/core/types";

import type { ChatScope } from "./contract";

/** What a new chat shows as this Agent's reach (R12): its one KB, on the KB line. */
export function scopeOfAgent(agent: Agent): ChatScope {
  return {
    agent: { id: agent.id, name: agent.name },
    kb: { id: agent.kbId, name: agent.kbName, missing: agent.kbMissing === true },
    toolSources: agent.kbMissing === true ? [] : [{ line: "kb", name: agent.kbName }],
  };
}
