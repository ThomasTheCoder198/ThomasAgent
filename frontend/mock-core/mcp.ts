import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";
import type { components } from "../lib/core/api.gen.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { readJson, sendPage, sendData, sendError, sendFieldError, sendNoContent } from "./http.ts";
type MCPServer = components["schemas"]["MCPServer"] & { tools?: components["schemas"]["Tool"][] };
type Tool = components["schemas"]["Tool"];
type Stored = { orgId: string; server: MCPServer; refreshes: number };
const servers = new Map<string, Stored>();
const CREATED = 201;
const MOCK_TOOL_TIMEOUT_MS = 30000;
const MOCK_AVAILABLE_TOOL_COUNT = 2;
const CHANGED_REFRESH = 2;
export function resetMcp(orgId?: string, prefix?: string) {
  for (const [id, row] of servers)
    if ((!orgId || row.orgId === orgId) && (!prefix || row.server.slug.startsWith(prefix)))
      servers.delete(id);
}
export function mcpTool(orgId: string, id: string) {
  return [...servers.values()]
    .filter((row) => row.orgId === orgId)
    .flatMap((row) => row.server.tools ?? [])
    .find((tool) => tool.id === id);
}
export function mcpSourcesOf(orgId: string) {
  return [...servers.values()]
    .filter((row) => row.orgId === orgId)
    .map(({ server }) => ({
      id: server.id,
      kind: "mcp" as const,
      name: server.name,
      slug: server.slug,
      status: server.status,
      reviewCount: (server.tools ?? []).filter((tool) => tool.needsReview && !tool.missing).length,
      sourceId: server.sourceId,
      toolCount: (server.tools ?? []).filter(
        (tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing,
      ).length,
    }));
}
function find(orgId: string, id: string) {
  const row = servers.get(id);
  return row?.orgId === orgId ? row : undefined;
}
async function create(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const input = await readJson<components["schemas"]["MCPServerCreate"]>(req);
  if (!input?.name || !/^[a-z][a-z0-9]{1,19}$/.test(input.slug) || !/^https?:\/\//.test(input.url))
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "url", code: "INVALID" }]);
  if ([...servers.values()].some((row) => row.orgId === orgId && row.server.slug === input.slug))
    return sendError(req, res, ErrorCode.MCP_SERVER_SLUG_TAKEN);
  const now = new Date().toISOString();
  const server: MCPServer = {
    ...input,
    id: randomUUID(),
    sourceId: randomUUID(),
    hasSecret: false,
    status: "unknown",
    lastErrorCode: "",
    lastCheckedAt: null,
    toolCount: 0,
    tools: [],
    createdAt: now,
    updatedAt: now,
  };
  servers.set(server.id, { orgId, server, refreshes: 0 });
  return sendData(res, server, CREATED);
}
async function putSecret(req: IncomingMessage, res: ServerResponse, server: MCPServer) {
  const input = await readJson<components["schemas"]["MCPServerSecret"]>(req);
  if (!input?.value?.trim())
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "value", code: "REQUIRED" }]);
  if (server.authKind !== "header")
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "authKind", code: "INVALID" }]);
  server.hasSecret = true;
  server.status = "unknown";
  server.lastErrorCode = "";
  return sendNoContent(res);
}
function check(server: MCPServer) {
  server.lastCheckedAt = new Date().toISOString();
  server.status = server.url.includes("unreachable.example")
    ? "unreachable"
    : server.authKind !== "none" && !server.hasSecret
      ? "auth_required"
      : "ok";
  server.lastErrorCode =
    server.status === "unreachable"
      ? ErrorCode.MCP_UNAVAILABLE
      : server.status === "auth_required"
        ? ErrorCode.MCP_AUTH_REQUIRED
        : "";
}
function test(res: ServerResponse, server: MCPServer) {
  check(server);
  sendData(res, {
    ok: server.status === "ok",
    toolCount: server.status === "ok" ? MOCK_AVAILABLE_TOOL_COUNT : 0,
    ...(server.lastErrorCode ? { errorCode: server.lastErrorCode } : {}),
  });
}
function refresh(req: IncomingMessage, res: ServerResponse, row: Stored) {
  const server = row.server;
  check(server);
  if (server.status !== "ok")
    return sendError(
      req,
      res,
      server.status === "auth_required" ? ErrorCode.MCP_AUTH_REQUIRED : ErrorCode.MCP_UNAVAILABLE,
    );
  row.refreshes += 1;
  if (row.refreshes === 1)
    server.tools = [newTool(server, "search_notes", true), newTool(server, "add_note", false)];
  if (row.refreshes === CHANGED_REFRESH)
    server.tools = (server.tools ?? []).map((tool) =>
      tool.name === "search_notes"
        ? { ...tool, description: "Search notes with revised filters", needsReview: true }
        : { ...tool, inActiveVersion: false, missing: true },
    );
  server.toolCount = (server.tools ?? []).filter((tool) => !tool.missing).length;
  sendData(res, { ...server, tools: undefined });
}
export async function mcpRoute(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  id?: string,
  action?: string,
) {
  if (!id) {
    if (req.method === "POST") return create(req, res, orgId);
    return sendPage(
      req,
      res,
      [...servers.values()]
        .filter((row) => row.orgId === orgId)
        .map(({ server }) => ({ ...server, tools: undefined }))
        .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)),
    );
  }
  const row = find(orgId, id);
  if (!row) return sendError(req, res, ErrorCode.MCP_SERVER_NOT_FOUND);
  return serverAction(req, res, row, action);
}
function serverAction(req: IncomingMessage, res: ServerResponse, row: Stored, action?: string) {
  if (action === "tools")
    return sendPage(
      req,
      res,
      (row.server.tools ?? [])
        .slice()
        .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)),
    );
  if (action === "secret") return putSecret(req, res, row.server);
  if (action === "oauth/start")
    return sendData(res, { authorizationUrl: "https://auth.example/authorize?state=" + randomUUID() });
  if (action === "test") return test(res, row.server);
  if (action === "refresh") return refresh(req, res, row);
  if (req.method === "DELETE") {
    servers.delete(row.server.id);
    return sendNoContent(res);
  }
  return sendData(res, { ...row.server, tools: undefined });
}
function newTool(server: MCPServer, name: string, readOnly: boolean): Tool {
  return {
    id: randomUUID(),
    name,
    modelName: "mcp_" + server.slug + "_" + name,
    description: readOnly ? "Search stored notes" : "Add a note",
    policy: readOnly ? "auto" : "ask",
    public: false,
    manifestPublic: false,
    readOnly,
    idempotent: readOnly,
    timeoutMs: MOCK_TOOL_TIMEOUT_MS,
    failureMode: "skip",
    inActiveVersion: true,
    source: "mcp",
    needsReview: false,
    missing: false,
    annotations: { readOnlyHint: readOnly, idempotentHint: readOnly },
  };
}
