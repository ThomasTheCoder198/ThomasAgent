import { randomUUID, createHash } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";
import type {
  AppDetail,
  AppSummary,
  AppTool,
  ToolCall,
  UpdateToolRequest,
  UploadAppRequest,
} from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { mcpTool } from "./mcp.ts";
import { composioTool } from "./composio.ts";
import { readJson, sendPage, sendData, sendError, sendFieldError, sendNoContent } from "./http.ts";
type Stored = { orgId: string; detail: AppDetail; manifests: Map<string, string> };
const apps = new Map<string, Stored>();
const calls = new Map<string, ToolCall[]>();
const CREATED = 201;
const CALL_SPACING_MS = 60000;
const FAILING_CALL_EVERY = 3;
const FIRST_FAILING_OFFSET = 2;
const CALL_BASE_DURATION_MS = 40;
const MANIFEST_MAX_BYTES = 262144;
const DEFAULT_TIMEOUT_MS = 10000;
/** Source metadata for Agent enablement; off and inactive definitions never count as offered tools. */
export function appSourcesOf(orgId: string) {
  return [...apps.values()]
    .filter((row) => row.orgId === orgId)
    .map(({ detail }) => ({
      id: detail.app.id,
      kind: "app" as const,
      name: detail.app.name,
      slug: detail.app.slug,
      hasActiveVersion: Boolean(detail.app.activeVersionId),
      reviewCount: 0,
      sourceId: detail.sourceId,
      toolCount: detail.tools.filter((tool) => tool.inActiveVersion && tool.policy !== "off").length,
    }));
}
export function resetTools() {
  apps.clear();
  calls.clear();
}
function found(orgId: string, id: string) {
  const app = apps.get(id);
  return app?.orgId === orgId ? app : undefined;
}
export function listApps(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const rows: AppSummary[] = [...apps.values()]
    .filter((row) => row.orgId === orgId)
    .map(({ detail }) => ({
      ...detail.app,
      sourceId: detail.sourceId,
      activeVersion: detail.versions.find((version) => version.active)?.version ?? "",
      toolCount: detail.tools.filter((tool) => tool.inActiveVersion).length,
    }))
    .sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id));
  sendPage(req, res, rows);
}
export function getApp(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  const row = found(orgId, id);
  return row
    ? sendData(res, { ...row.detail, tools: undefined, versions: undefined })
    : sendError(req, res, ErrorCode.APP_NOT_FOUND);
}
// The fake accepts the synthetic scalar/block YAML used by the browser fixtures; core owns full YAML/schema validation.
function scalar(yaml: string, key: string) {
  return yaml.match(new RegExp(`^\\s*${key}:\\s*["']?([^\\n"']+)`, "m"))?.[1]?.trim() ?? "";
}
function defaultPolicy(readOnly: boolean): AppTool["policy"] {
  return readOnly ? "auto" : "ask";
}
function policyOf(old: AppTool | undefined, readOnly: boolean): AppTool["policy"] {
  if (old?.policy === "auto" && !readOnly) return "ask";
  return old?.policy ?? defaultPolicy(readOnly);
}
function boolValue(block: string, key: string, fallback: boolean) {
  const value = scalar(block, key);
  return value ? value === "true" : fallback;
}
function definition(block: string, slug: string, previous: AppTool[]): AppTool {
  const name = (block.split(/\r?\n/)[0] ?? "").trim();
  const old = previous.find((tool) => tool.name === name);
  const readOnly = boolValue(block, "readOnly", false);
  const manifestPublic = boolValue(block, "public", false);
  return {
    id: old?.id ?? randomUUID(),
    name,
    modelName: `app_${slug}_${name}`,
    description: scalar(block, "description"),
    policy: policyOf(old, readOnly),
    public: manifestPublic && (old?.public ?? false),
    manifestPublic,
    readOnly,
    idempotent: boolValue(block, "idempotent", readOnly),
    timeoutMs: Number(scalar(block, "timeoutMs")) || DEFAULT_TIMEOUT_MS,
    failureMode: scalar(block, "failureMode") === "abort" ? "abort" : "skip",
    inActiveVersion: true,
  };
}
function definitions(manifest: string, slug: string, previous: AppTool[]): AppTool[] {
  const active = manifest
    .split(/^\s*- name:\s*/m)
    .slice(1)
    .map((block) => definition(block, slug, previous));
  const dropped = previous
    .filter((tool) => !active.some((next) => next.name === tool.name))
    .map((tool) => ({
      ...tool,
      inActiveVersion: false,
      description: "",
      manifestPublic: false,
      readOnly: false,
      idempotent: false,
      timeoutMs: 0,
      failureMode: "" as const,
    }));
  return [...active, ...dropped];
}
function manifestProblem(manifest: string) {
  if (!manifest.trim()) return { field: "manifest", code: "REQUIRED" };
  if (Buffer.byteLength(manifest) > MANIFEST_MAX_BYTES) return { field: "manifest", code: "TOO_LARGE" };
  if (!scalar(manifest, "id")) return { field: "id", code: "REQUIRED" };
  if (!scalar(manifest, "version")) return { field: "version", code: "REQUIRED" };
  if (manifest.includes("additionalProperties: true"))
    return { field: "tools/0/inputSchema", code: "NOT_CLOSED" };
}
function newApp(orgId: string, manifest: string): Stored {
  const id = randomUUID(),
    now = new Date().toISOString(),
    slug = scalar(manifest, "id");
  const row: Stored = {
    orgId,
    detail: {
      app: {
        id,
        slug,
        name: scalar(manifest, "name") || slug,
        activeVersionId: null,
        createdAt: now,
        updatedAt: now,
      },
      versions: [],
      tools: [],
      audience: id,
      sourceId: randomUUID(),
    },
    manifests: new Map(),
  };
  apps.set(id, row);
  return row;
}
export async function uploadApp(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<UploadAppRequest>(req),
    manifest = body?.manifest ?? "";
  const problem = manifestProblem(manifest);
  if (problem) return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [problem]);
  const stored = storeManifest(orgId, manifest, body?.activate === true);
  if (!stored) return sendError(req, res, ErrorCode.APP_VERSION_EXISTS);
  sendData(
    res,
    { ...stored.row.detail, tools: undefined, versions: undefined },
    stored.existed ? undefined : CREATED,
  );
}
function storeManifest(orgId: string, manifest: string, shouldActivate: boolean) {
  const slug = scalar(manifest, "id"),
    version = scalar(manifest, "version");
  const row =
    [...apps.values()].find((app) => app.orgId === orgId && app.detail.app.slug === slug) ??
    newApp(orgId, manifest);
  const hash = createHash("sha256").update(manifest).digest("hex");
  const old = row.detail.versions.find((v) => v.version === version);
  if (old && old.sha256 !== hash) return undefined;
  const next = old ?? newVersion(manifest, version, hash);
  if (!old) {
    row.detail.versions.unshift(next);
    row.manifests.set(next.id, manifest);
  }
  if (!row.detail.app.activeVersionId || shouldActivate) activate(row, next.id);
  return { row, existed: !!old };
}
function newVersion(manifest: string, version: string, hash: string) {
  return {
    id: randomUUID(),
    version,
    sha256: hash,
    baseUrl: scalar(manifest, "baseUrl"),
    createdAt: new Date().toISOString(),
    active: false,
  };
}
function activate(row: Stored, versionId: string) {
  row.detail.app.activeVersionId = versionId;
  row.detail.versions.forEach((version) => {
    version.active = version.id === versionId;
  });
  row.detail.tools = definitions(row.manifests.get(versionId) ?? "", row.detail.app.slug, row.detail.tools);
}
export function activateVersion(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  id: string,
  versionId: string,
) {
  const row = found(orgId, id);
  if (!row) return sendError(req, res, ErrorCode.APP_NOT_FOUND);
  if (!row.detail.versions.some((v) => v.id === versionId))
    return sendError(req, res, ErrorCode.APP_VERSION_NOT_FOUND);
  activate(row, versionId);
  sendData(res, { ...row.detail, tools: undefined, versions: undefined });
}
export function deleteApp(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  if (!found(orgId, id)) return sendError(req, res, ErrorCode.APP_NOT_FOUND);
  apps.delete(id);
  sendNoContent(res);
}
function findTool(orgId: string, id: string) {
  const tool =
    mcpTool(orgId, id) ??
    composioTool(orgId, id) ??
    [...apps.values()]
      .filter((row) => row.orgId === orgId)
      .flatMap((row) => row.detail.tools)
      .find((tool) => tool.id === id);
  return tool;
}
export async function updateTool(req: IncomingMessage, res: ServerResponse, orgId: string, id: string) {
  const tool = findTool(orgId, id);
  if (!tool) return sendError(req, res, ErrorCode.TOOL_NOT_FOUND);
  const patch = await readJson<UpdateToolRequest>(req);
  if (patch?.public && !tool.manifestPublic)
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [
      { field: "public", code: "NOT_PUBLIC_IN_MANIFEST" },
    ]);
  applyToolPatch(tool, patch ?? {});
  sendData(res, tool);
}
function applyToolPatch(tool: AppTool, patch: UpdateToolRequest) {
  if (patch.policy) tool.policy = patch.policy;
  if (patch.public !== undefined) tool.public = patch.public;
  if (patch.reviewed === true || patch.policy !== undefined) tool.needsReview = false;
}
export function signingKeys(_req: IncomingMessage, res: ServerResponse) {
  sendData(res, {
    jwksPath: "/.well-known/jwks.json",
    keys: [
      { kid: "synthetic-current", publicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", current: true },
      {
        kid: "synthetic-previous",
        publicKey: "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA=",
        current: false,
      },
    ],
  });
}
/** Test hook: seeds `count` calls for an App so the call history pager has pages (newest first). */
export function seedToolCalls(appId: string, count: number) {
  const base = Date.parse("2026-11-04T10:00:00Z");
  calls.set(
    appId,
    Array.from({ length: count }, (_, i) => ({
      id: randomUUID(),
      at: new Date(base - i * CALL_SPACING_MS).toISOString(),
      tool: `app_seeded_tool_${i + 1}`,
      status: i % FAILING_CALL_EVERY === FIRST_FAILING_OFFSET ? "error" : "success",
      errorCode: i % FAILING_CALL_EVERY === FIRST_FAILING_OFFSET ? "APP_UNAVAILABLE" : "",
      source: "app",
      appVersion: "1.0.0",
      approvalId: "",
      channel: "app",
      durationMs: CALL_BASE_DURATION_MS + i,
      runId: null,
    })),
  );
}
export function appIdBySlug(orgId: string, slug: string) {
  return [...apps.values()].find((row) => row.orgId === orgId && row.detail.app.slug === slug)?.detail.app.id;
}
export function toolCalls(req: IncomingMessage, res: ServerResponse) {
  const appId = new URL(req.url ?? "/", "http://mock-core").searchParams.get("appId");
  sendPage(req, res, appId ? (calls.get(appId) ?? []) : []);
}

export function appCollection(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  id: string,
  collection: string,
) {
  const row = apps.get(id);
  if (!row || row.orgId !== orgId) return sendError(req, res, ErrorCode.APP_NOT_FOUND);
  if (collection === "tools")
    return sendPage(
      req,
      res,
      row.detail.tools.slice().sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)),
    );
  return sendPage(
    req,
    res,
    row.detail.versions
      .slice()
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt) || b.id.localeCompare(a.id)),
  );
}
