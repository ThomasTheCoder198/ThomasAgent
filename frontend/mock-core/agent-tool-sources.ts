import type { IncomingMessage, ServerResponse } from "node:http";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { listAgentsOf } from "./agents.ts";
import { appSourcesOf } from "./tools.ts";
import { mcpSourcesOf } from "./mcp.ts";
import { composioSourcesOf } from "./composio.ts";
import { readJson, sendPage, sendData, sendError, sendFieldError } from "./http.ts";
import { KB_TOOL_NAMES } from "../features/chat/contract.ts";

const MAX_TOOLS = 40;
const selections = new Map<string, string[]>();
const keyOf = (orgId: string, agentId: string) => `${orgId}:${agentId}`;

/** Joins `POST /__mock/reset`: seeded Agents keep their ids across a reset, so their old selections must not outlive it. */
export function resetToolSources() {
  selections.clear();
}

export async function agentToolSources(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  agentId: string,
) {
  const agent = listAgentsOf(orgId).find((agent) => agent.id === agentId);
  if (!agent) return sendError(req, res, ErrorCode.AGENT_NOT_FOUND);
  const available = [...appSourcesOf(orgId), ...mcpSourcesOf(orgId), ...composioSourcesOf(orgId)];
  const count = (ids: string[]) =>
    (agent.kbMissing ? 0 : KB_TOOL_NAMES.length) +
    available.filter((app) => ids.includes(app.sourceId)).reduce((sum, app) => sum + app.toolCount, 0);
  let ids = selections.get(keyOf(orgId, agentId)) ?? [];
  if (req.method === "PUT") {
    const input = await readJson<{ sourceIds?: unknown }>(req);
    if (
      !Array.isArray(input?.sourceIds) ||
      input.sourceIds.some((id) => typeof id !== "string" || !available.some((app) => app.sourceId === id))
    )
      return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "sourceIds", code: "INVALID" }]);
    ids = [...new Set(input.sourceIds as string[])];
    if (count(ids) > MAX_TOOLS)
      return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [
        { field: "sourceIds", code: "TOO_MANY_TOOLS" },
      ]);
    selections.set(keyOf(orgId, agentId), ids);
  }
  ids = ids.filter((id) => available.some((app) => app.sourceId === id));
  if (req.method === "GET")
    return sendPage(req, res, ids.slice().sort(), {
      mapData: (sourceIds) => ({ sourceIds, toolCount: count(ids), maxTools: MAX_TOOLS }),
    });
  sendData(res, { sourceIds: ids, toolCount: count(ids), maxTools: MAX_TOOLS });
}
