import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import { pageQuery, type FetchPage } from "@/lib/pagination";
import type { Agent, AgentCreate, AgentPatch } from "@/lib/core/types";

import { AGENT_PATHS } from "./contract";

export function createAgent(orgId: string, input: AgentCreate, locale: Locale): Promise<Agent> {
  return apiFetch<Agent>(AGENT_PATHS.agents(orgId), { method: "POST", body: JSON.stringify(input), locale });
}

export function patchAgent(orgId: string, id: string, patch: AgentPatch, locale: Locale): Promise<Agent> {
  return apiFetch<Agent>(AGENT_PATHS.agent(orgId, id), {
    method: "PATCH",
    body: JSON.stringify(patch),
    locale,
  });
}

export async function deleteAgent(orgId: string, id: string, locale: Locale): Promise<void> {
  await apiFetch<undefined>(AGENT_PATHS.agent(orgId, id), { method: "DELETE", locale });
}

/** One page of an org's Agents; `q` searches by name. */
export const listAgentsPage =
  (orgId: string, locale: Locale): FetchPage<Agent> =>
  async (cursor, limit, q, signal) => {
    const { data, page } = await apiFetchPage<Agent[]>(
      `${AGENT_PATHS.agents(orgId)}?${pageQuery(limit, cursor, q)}`,
      {
        locale,
        signal,
      },
    );
    return { data, page };
  };
