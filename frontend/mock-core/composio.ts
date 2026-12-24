import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";
import type { components } from "../lib/core/api.gen.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { readJson, sendPage, sendData, sendError, sendFieldError, sendNoContent } from "./http.ts";
import { MOCK_MAX_TOOLKITS, resetToolkitAccounts, toolkitRoute } from "./composio-toolkits.ts";
type Settings = components["schemas"]["ComposioSettings"] & { tools?: components["schemas"]["Tool"][] };
type Tool = components["schemas"]["Tool"];
// Core's limits on an org's toolkit list (contracts/core.yaml).
const COMPOSIO_MAX_TOOLKITS = 50;
const COMPOSIO_TOOLKIT_PATTERN = /^[a-z0-9_]{1,64}$/;
let platformConfigured = true;
const connections = new Map<string, Settings>();
const accountStatuses = new Map<string, string>();
const policies: Record<string, Tool["policy"]> = {
  COMPOSIO_SEARCH_TOOLS: "auto",
  COMPOSIO_GET_TOOL_SCHEMAS: "auto",
  COMPOSIO_MANAGE_CONNECTIONS: "auto",
  COMPOSIO_MULTI_EXECUTE_TOOL: "ask",
  COMPOSIO_REMOTE_BASH_TOOL: "off",
  COMPOSIO_REMOTE_WORKBENCH: "off",
};
export function resetComposio(orgId?: string, status?: string) {
  platformConfigured = status !== "unconfigured";
  resetToolkitAccounts(orgId);
  if (!orgId) {
    connections.clear();
    accountStatuses.clear();
    return;
  }
  connections.delete(orgId);
  accountStatuses.delete(orgId);
  if (status === "pending" || status === "active") {
    accountStatuses.set(orgId, status === "active" ? "ACTIVE" : "INITIATED");
    connections.set(orgId, {
      configured: true,
      hasKey: true,
      sourceId: randomUUID(),
      toolkits: ["github"],
      status: "ok",
      lastErrorCode: "",
      maxToolkits: 50,
    });
  }
  if (status === "unavailable" || status === "rejected")
    connections.set(orgId, {
      configured: true,
      hasKey: true,
      sourceId: randomUUID(),
      toolkits: ["github"],
      status,
      lastErrorCode: status === "unavailable" ? ErrorCode.COMPOSIO_UNAVAILABLE : ErrorCode.COMPOSIO_REJECTED,
      maxToolkits: 50,
    });
}
function settingsOf(orgId: string): Settings {
  let settings = connections.get(orgId);
  if (!settings) {
    settings = {
      configured: platformConfigured,
      hasKey: platformConfigured,
      toolkits: [],
      status: "unknown",
      lastErrorCode: "",
      maxToolkits: MOCK_MAX_TOOLKITS,
    };
    connections.set(orgId, settings);
  }
  settings.configured = platformConfigured;
  settings.hasKey = platformConfigured;
  return settings;
}
export function composioTool(orgId: string, id: string) {
  return connections.get(orgId)?.tools?.find((tool) => tool.id === id);
}
export function composioSourcesOf(orgId: string) {
  const settings = connections.get(orgId);
  return settings?.sourceId
    ? [
        {
          id: settings.sourceId,
          kind: "composio" as const,
          name: "Composio",
          slug: "composio",
          status: settings.status,
          reviewCount: (settings.tools ?? []).filter((tool) => tool.needsReview && !tool.missing).length,
          sourceId: settings.sourceId,
          toolCount: (settings.tools ?? []).filter(
            (tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing,
          ).length,
        },
      ]
    : [];
}
function discover(settings: Settings) {
  const previous = settings.tools ?? [];
  settings.tools = Object.entries(policies).map(([name, policy]): Tool => ({
    id: previous.find((tool) => tool.name === name)?.id ?? randomUUID(),
    name,
    modelName: name,
    description: "Synthetic Composio meta tool: " + name,
    policy: previous.find((tool) => tool.name === name)?.policy ?? policy,
    public: false,
    manifestPublic: false,
    readOnly: policy === "auto",
    idempotent: policy === "auto",
    timeoutMs: 0,
    failureMode: "skip",
    inActiveVersion: true,
    source: "composio",
    needsReview: false,
    missing: false,
  }));
  settings.status = "ok";
  settings.lastErrorCode = "";
}
async function putToolkits(req: IncomingMessage, res: ServerResponse, settings: Settings) {
  const input = await readJson<components["schemas"]["ComposioSettingsUpdate"]>(req);
  if (
    !Array.isArray(input?.toolkits) ||
    input.toolkits.length > COMPOSIO_MAX_TOOLKITS ||
    input.toolkits.some((value) => typeof value !== "string" || !COMPOSIO_TOOLKIT_PATTERN.test(value))
  )
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "toolkits", code: "INVALID" }]);
  if (!settings.hasKey) return sendError(req, res, ErrorCode.COMPOSIO_NOT_CONFIGURED);
  // The real core drops repeats and keeps order instead of refusing them.
  settings.toolkits = [...new Set(input.toolkits)];
  settings.sourceId ??= randomUUID();
  settings.configured = settings.hasKey;
  settings.status = "unknown";
  settings.lastErrorCode = "";
  return sendData(res, { ...settings, tools: undefined });
}
function sessionAction(
  req: IncomingMessage,
  res: ServerResponse,
  settings: Settings,
  action: string,
  orgId: string,
) {
  if (!settings.configured) return sendError(req, res, ErrorCode.COMPOSIO_NOT_CONFIGURED);
  if (settings.status === "unavailable" || settings.status === "rejected")
    return sendError(
      req,
      res,
      settings.status === "unavailable" ? ErrorCode.COMPOSIO_UNAVAILABLE : ErrorCode.COMPOSIO_REJECTED,
    );
  if (action === "refresh") {
    discover(settings);
    return sendData(res, { ...settings, tools: undefined });
  }
  const accounts: components["schemas"]["ComposioAccount"][] = settings.toolkits.map((toolkit) => ({
    toolkit,
    status: accountStatuses.get(orgId) ?? "ACTIVE",
    createdAt: "2026-11-02T00:00:00Z",
  }));
  return sendPage(req, res, accounts);
}
export function composioRoute(req: IncomingMessage, res: ServerResponse, orgId: string, action?: string) {
  if (action === "tools")
    return sendPage(
      req,
      res,
      (settingsOf(orgId).tools ?? [])
        .slice()
        .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)),
    );
  const settings = settingsOf(orgId);
  if (action?.startsWith("toolkits"))
    return toolkitRoute(req, res, orgId, settings, action.split("/").slice(1));
  if (req.method === "DELETE") {
    resetToolkitAccounts(orgId);
    connections.delete(orgId);
    accountStatuses.delete(orgId);
    return sendNoContent(res);
  }
  if (action === "key") return sendError(req, res, ErrorCode.NOT_FOUND);
  if (req.method === "PUT") return putToolkits(req, res, settings);
  if (action === "refresh" || action === "accounts") return sessionAction(req, res, settings, action, orgId);
  return sendData(res, { ...settings, tools: undefined });
}
