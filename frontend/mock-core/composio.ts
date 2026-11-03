import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";
import type { components, operations } from "../lib/core/api.gen.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { readJson, sendData, sendError, sendFieldError, sendNoContent } from "./http.ts";
import {
  COMPOSIO_MAX_TOOLKITS,
  COMPOSIO_TOOLKIT_PATTERN,
  validComposioKey,
} from "../features/tools/composio/validation.ts";
type Settings = components["schemas"]["ComposioSettings"];
type Tool = components["schemas"]["Tool"];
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
    });
}
function settingsOf(orgId: string): Settings {
  let settings = connections.get(orgId);
  if (!settings) {
    settings = { configured: false, hasKey: false, toolkits: [], status: "unknown", lastErrorCode: "" };
    connections.set(orgId, settings);
  }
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
async function putKey(req: IncomingMessage, res: ServerResponse, settings: Settings) {
  const input =
    await readJson<operations["putComposioKey"]["requestBody"]["content"]["application/json"]>(req);
  if (!input || typeof input.value !== "string" || !validComposioKey(input.value))
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "value", code: "INVALID" }]);
  // Retain only the presence bit, never the synthetic credential.
  settings.hasKey = true;
  settings.sourceId ??= randomUUID();
  settings.configured = settings.toolkits.length > 0;
  settings.status = "unknown";
  settings.lastErrorCode = "";
  return sendNoContent(res);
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
  settings.configured = settings.hasKey && settings.toolkits.length > 0;
  settings.status = "unknown";
  settings.lastErrorCode = "";
  return sendData(res, settings);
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
    return sendData(res, settings);
  }
  const accounts: components["schemas"]["ComposioAccount"][] = settings.toolkits.map((toolkit) => ({
    toolkit,
    status: accountStatuses.get(orgId) ?? "ACTIVE",
    createdAt: "2026-11-02T00:00:00Z",
  }));
  return sendData(res, accounts);
}
export function composioRoute(req: IncomingMessage, res: ServerResponse, orgId: string, action?: string) {
  const settings = settingsOf(orgId);
  if (req.method === "DELETE") {
    connections.delete(orgId);
    accountStatuses.delete(orgId);
    return sendNoContent(res);
  }
  if (action === "key") return putKey(req, res, settings);
  if (req.method === "PUT") return putToolkits(req, res, settings);
  if (action === "refresh" || action === "accounts") return sessionAction(req, res, settings, action, orgId);
  return sendData(res, settings);
}
