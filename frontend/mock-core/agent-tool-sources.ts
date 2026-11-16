import type { IncomingMessage, ServerResponse } from "node:http";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { listAgentsOf } from "./agents.ts";
import { appSourcesOf } from "./tools.ts";
import { mcpSourcesOf } from "./mcp.ts";
import { composioSourcesOf } from "./composio.ts";
import { readJson, sendPage, sendData, sendError, sendFieldError } from "./http.ts";
import { KB_TOOL_NAMES } from "../features/chat/contract.ts";
import type { components } from "../lib/core/api.gen.ts";
import { foldSourceSearch } from "../features/agents/source-filter.ts";

type SourceOption = components["schemas"]["AgentSourceOption"];

async function readSourceIds(
  req: IncomingMessage,
  res: ServerResponse,
  available: Omit<SourceOption, "enabled">[],
): Promise<string[] | undefined> {
  const input = await readJson<{ sourceIds?: unknown }>(req);
  if (
    !Array.isArray(input?.sourceIds) ||
    input.sourceIds.some(
      (id) => typeof id !== "string" || !available.some((source) => source.sourceId === id),
    )
  ) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "sourceIds", code: "INVALID" }]);
    return;
  }
  return [...new Set(input.sourceIds as string[])];
}

function sourceOptions(
  req: IncomingMessage,
  res: ServerResponse,
  available: Omit<SourceOption, "enabled">[],
  ids: string[],
) {
  const query = new URL(req.url ?? "/", "http://mock-core").searchParams;
  const kind = query.get("kind");
  const scope = query.get("scope") ?? "all";
  if (!["app", "mcp", "composio"].includes(kind ?? "") || !["all", "enabled", "attention"].includes(scope))
    return sendError(req, res, ErrorCode.VALIDATION_FAILED);
  const q = foldSourceSearch((query.get("q") ?? "").trim());
  const rows = available
    .filter(
      (row) =>
        row.kind === kind &&
        (!q || foldSourceSearch(row.name).includes(q) || foldSourceSearch(row.slug).includes(q)),
    )
    .map((row) => ({ ...row, enabled: ids.includes(row.sourceId) }))
    .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
  const attention = (row: SourceOption) =>
    Boolean((row.status && row.status !== "ok") || row.hasActiveVersion === false || row.reviewCount > 0);
  const counts = {
    all: rows.length,
    enabled: rows.filter((row) => row.enabled).length,
    attention: rows.filter(attention).length,
  };
  return sendPage(
    req,
    res,
    rows.filter((row) => scope === "all" || (scope === "enabled" ? row.enabled : attention(row))),
    { counts },
  );
}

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
  if (new URL(String(req.url), "http://mock-core").pathname.endsWith("/source-options"))
    return sourceOptions(req, res, available, ids);
  if (req.method === "PUT" || req.method === "POST") {
    const parsed = await readSourceIds(req, res, available);
    if (!parsed) return;
    ids = parsed;
    if (req.method === "POST") return sendData(res, { toolCount: count(ids), maxTools: MAX_TOOLS });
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
