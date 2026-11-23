import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { GoogleConnection, KbSource, KbSourceInput } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { mockConfig } from "./config.ts";
import { readJson, sendData, sendError, sendNoContent, sendPage } from "./http.ts";
import { DEMO_KB_ID, DEMO_ORG_ID } from "./orgs.ts";

/**
 * Core's Google routes (M5 5.4): one connection per org and Docs/Sheets linked per KB, faked without Google. The
 * consent screen is `/__mock/google/consent`, which connects the org and redirects to the web's `/google/connected`
 * page like core's callback does. A Drive id containing `slides` is a file that is not a Doc or Sheet; `sheet` makes
 * a Sheet. A new or re-synced source reads `syncing` for `SYNC_READS` list calls, then `ready`.
 */
const HTTP_CREATED = 201;
const HTTP_ACCEPTED = 202;
const HTTP_FOUND = 302;
const SYNC_READS = 2;
const PICKER_TOKEN_TTL_MS = 3_600_000;
const MOCK_EMAIL = "owner@thomas.local";
const CONNECTED_PATH = "/google/connected";
const SEEDED_AT = "2026-11-20T08:00:00Z";

type Stored = KbSource & { orgId: string; readsLeft: number };

const connections = new Map<string, GoogleConnection>();
const sources = new Map<string, Stored>();
/** `/__mock/google?configured=0` plays a deployment without `CORE_GOOGLE_CLIENT_ID`. */
let configured = true;

const none = (): GoogleConnection => ({ configured, status: "none", email: null, connectedAt: null });
const connection = (orgId: string): GoogleConnection => ({
  ...(connections.get(orgId) ?? none()),
  configured,
});

function seedSource(orgId: string, kbId: string, change: Partial<KbSource>) {
  const id = randomUUID();
  sources.set(id, {
    id,
    kbId,
    kind: "google_doc",
    driveFileId: `drive-${id}`,
    name: "Quy trình hoàn tiền",
    fileId: null,
    status: "ready",
    errorCode: null,
    modifiedTime: SEEDED_AT,
    lastSyncedAt: SEEDED_AT,
    orgId,
    readsLeft: 0,
    ...change,
  });
}

/** Joins `POST /__mock/reset`: the demo org is connected and its default KB has three sources in different states. */
export function resetGoogle() {
  configured = true;
  connections.clear();
  sources.clear();
  connections.set(DEMO_ORG_ID, {
    configured,
    status: "connected",
    email: MOCK_EMAIL,
    connectedAt: SEEDED_AT,
  });
  seedSource(DEMO_ORG_ID, DEMO_KB_ID, {});
  seedSource(DEMO_ORG_ID, DEMO_KB_ID, { name: "Bảng giá 2026", kind: "google_sheet" });
  seedSource(DEMO_ORG_ID, DEMO_KB_ID, {
    name: "Bản trình bày cũ",
    status: "failed",
    errorCode: ErrorCode.GOOGLE_FILE_NOT_SUPPORTED,
  });
}
resetGoogle();

/** `POST /__mock/google?orgId=&status=connected|revoked|none&configured=0|1`: put the fake in a state for a check. */
export function setGoogleState(params: URLSearchParams) {
  if (params.has("configured")) configured = params.get("configured") !== "0";
  const orgId = params.get("orgId") ?? DEMO_ORG_ID;
  const status = params.get("status");
  if (status === "none") connections.delete(orgId);
  else if (status === "connected" || status === "revoked")
    connections.set(orgId, { configured, status, email: MOCK_EMAIL, connectedAt: SEEDED_AT });
  if (status === "connected") restoreSources(orgId);
  if (status === "revoked")
    for (const s of sources.values())
      if (s.orgId === orgId) sources.set(s.id, { ...s, status: "auth_required" });
}

/** A connection made again: the sources that waited for it sync again (core's next run would). */
function restoreSources(orgId: string) {
  for (const s of sources.values())
    if (s.orgId === orgId && s.status === "auth_required") sources.set(s.id, { ...s, status: "ready" });
}

export function getConnection(_req: IncomingMessage, res: ServerResponse, orgId: string) {
  sendData(res, connection(orgId));
}

/** Core answers Google's consent URL; the fake's stands in for Google and comes back like core's callback. */
export function startAuth(req: IncomingMessage, res: ServerResponse, orgId: string) {
  if (!configured) return sendError(req, res, ErrorCode.GOOGLE_NOT_CONNECTED);
  const url = `${mockConfig.publicUrl}/__mock/google/consent?orgId=${encodeURIComponent(orgId)}`;
  sendData(res, { authorizationUrl: url });
}

/** The fake consent screen: `?deny=1` fails like a refused consent (`GOOGLE_OAUTH_FAILED`). */
export function consent(req: IncomingMessage, res: ServerResponse) {
  const params = new URL(req.url ?? "/", mockConfig.publicUrl).searchParams;
  const orgId = params.get("orgId") ?? "";
  const target = new URL(CONNECTED_PATH, mockConfig.webOrigin);
  if (params.get("deny")) {
    target.searchParams.set("status", "failed");
    target.searchParams.set("code", ErrorCode.GOOGLE_OAUTH_FAILED);
  } else {
    connections.set(orgId, {
      configured,
      status: "connected",
      email: MOCK_EMAIL,
      connectedAt: new Date().toISOString(),
    });
    restoreSources(orgId);
    target.searchParams.set("status", "connected");
  }
  res.writeHead(HTTP_FOUND, { Location: target.toString() });
  res.end();
}

export function disconnect(_req: IncomingMessage, res: ServerResponse, orgId: string) {
  connections.delete(orgId);
  sendNoContent(res);
}

export function pickerConfig(req: IncomingMessage, res: ServerResponse, orgId: string) {
  if (connection(orgId).status !== "connected") return sendError(req, res, ErrorCode.GOOGLE_NOT_CONNECTED);
  sendData(res, {
    apiKey: "mock-api-key",
    appId: "mock-app",
    clientId: "mock-client.apps.googleusercontent.com",
    accessToken: "mock-drive-file-token",
    expiresAt: new Date(Date.now() + PICKER_TOKEN_TTL_MS).toISOString(),
  });
}

/** The fake's own bookkeeping, never sent. */
const HIDDEN: ReadonlySet<string> = new Set(["orgId", "readsLeft"]);
const visible = (stored: Stored): KbSource =>
  Object.fromEntries(Object.entries(stored).filter(([name]) => !HIDDEN.has(name))) as KbSource;

/** Each list call moves a syncing source one read closer to `ready`, so polling shows it settle. */
function advance(source: Stored): Stored {
  if (source.status !== "syncing") return source;
  const next: Stored =
    source.readsLeft > 1
      ? { ...source, readsLeft: source.readsLeft - 1 }
      : {
          ...source,
          status: "ready",
          readsLeft: 0,
          lastSyncedAt: new Date().toISOString(),
          fileId: source.fileId,
        };
  sources.set(source.id, next);
  return next;
}

export function listSources(req: IncomingMessage, res: ServerResponse, orgId: string, kbId: string) {
  const items = [...sources.values()].filter((s) => s.orgId === orgId && s.kbId === kbId).map(advance);
  sendPage(req, res, items.map(visible));
}

export async function addSource(req: IncomingMessage, res: ServerResponse, orgId: string, kbId: string) {
  const input = await readJson<KbSourceInput>(req);
  const driveFileId = typeof input?.driveFileId === "string" ? input.driveFileId : "";
  if (!driveFileId) return sendError(req, res, ErrorCode.VALIDATION_FAILED);
  if (connection(orgId).status !== "connected") return sendError(req, res, ErrorCode.GOOGLE_AUTH_REQUIRED);
  if (driveFileId.includes("slides")) return sendError(req, res, ErrorCode.GOOGLE_FILE_NOT_SUPPORTED);
  const taken = [...sources.values()].some(
    (s) => s.orgId === orgId && s.kbId === kbId && s.driveFileId === driveFileId,
  );
  if (taken) return sendError(req, res, ErrorCode.KB_SOURCE_CONFLICT);
  const id = randomUUID();
  const sheet = driveFileId.includes("sheet");
  const stored: Stored = {
    id,
    kbId,
    kind: sheet ? "google_sheet" : "google_doc",
    driveFileId,
    name: sheet ? "Bảng chi phí quý" : "Hướng dẫn nhân viên mới",
    fileId: null,
    status: "syncing",
    errorCode: null,
    modifiedTime: new Date().toISOString(),
    lastSyncedAt: null,
    orgId,
    readsLeft: SYNC_READS,
  };
  sources.set(id, stored);
  sendData(res, visible(stored), HTTP_CREATED);
}

function owned(req: IncomingMessage, res: ServerResponse, orgId: string, kbId: string, id: string) {
  const found = sources.get(id);
  if (found && found.orgId === orgId && found.kbId === kbId) return found;
  sendError(req, res, ErrorCode.KB_SOURCE_NOT_FOUND);
  return undefined;
}

/** 202 with no body, like core: the re-import runs in the background. */
export function syncSource(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  kbId: string,
  id: string,
) {
  const found = owned(req, res, orgId, kbId, id);
  if (!found) return;
  if (connection(orgId).status !== "connected") return sendError(req, res, ErrorCode.GOOGLE_AUTH_REQUIRED);
  sources.set(id, { ...found, status: "syncing", errorCode: null, readsLeft: SYNC_READS });
  res.writeHead(HTTP_ACCEPTED);
  res.end();
}

export function deleteSource(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  kbId: string,
  id: string,
) {
  if (!owned(req, res, orgId, kbId, id)) return;
  sources.delete(id);
  sendNoContent(res);
}
