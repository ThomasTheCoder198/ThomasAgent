import { randomBytes, randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { McpKey, McpKeyInput, McpKeyPatch } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { readJson, sendData, sendError, sendFieldError, sendPage } from "./http.ts";

/** An Agent's MCP keys. Core's contract: operator-only, secret shown once, revoke idempotent. All synthetic. */
type Row = { key: Omit<McpKey, "status">; revokedAt: string | null };
type Mode = "ok" | "disabled" | "error" | "empty" | "many";

const HTTP_CREATED = 201;
const NAME_MAX = 80;
const RATE_MIN = 1;
const RATE_MAX = 600;
const KEY_LIMIT = 20;
const SECRET_LENGTH = 32;
const BASE62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";
const DAY_MS = 86_400_000;
const HOUR_MS = 3_600_000;
const MANY_KEYS = 13;
const PREFIX_LENGTH = 8;
const MINUTE_MS = 60_000;
/** Seeded shapes: an active key used a few minutes ago, one expiring in four days, one that expired two days ago. */
const RECENT_USE_MIN = 5;
const SOON_DAYS = 4;
const EXPIRED_DAYS_AGO = 2;
const REVOKED_USE_DAYS_AGO = 3;
const LATE_USE_HOURS = 2;

const stores = new Map<string, Row[]>();
/** One switch for the whole fake: the tab's states (listener off, load error, empty, paged) are reachable by hand. */
let mode: Mode = "ok";

const storeKey = (orgId: string, agentId: string) => `${orgId}/${agentId}`;
const endpointOf = (agentId: string) => `https://mcp.thomas.local/mcp/v1/agents/${agentId}`;

function secretOf(): { secret: string; prefix: string } {
  const bytes = randomBytes(SECRET_LENGTH);
  const body = Array.from(bytes, (b) => BASE62[b % BASE62.length]).join("");
  const secret = `mcp_${body}`;
  return { secret, prefix: secret.slice(0, PREFIX_LENGTH) };
}

function row(name: string, patch: Partial<Row["key"]> & { revoked?: boolean } = {}): Row {
  const { revoked, ...rest } = patch;
  const now = Date.now();
  return {
    key: {
      id: randomUUID(),
      name,
      keyPrefix: secretOf().prefix,
      ratePerMinute: null,
      dailyCapUsd: null,
      expiresAt: null,
      lastUsedAt: null,
      callsToday: 0,
      spendTodayUsd: 0,
      createdAt: new Date(now - DAY_MS).toISOString(),
      ...rest,
    },
    revokedAt: revoked ? new Date(now - HOUR_MS).toISOString() : null,
  };
}

function seed(): Row[] {
  const now = Date.now();
  if (mode === "empty") return [];
  const rows = [
    row("Claude Code của An", {
      ratePerMinute: 30,
      dailyCapUsd: 5,
      callsToday: 42,
      spendTodayUsd: 0.4312,
      lastUsedAt: new Date(now - RECENT_USE_MIN * MINUTE_MS).toISOString(),
    }),
    row("App đối tác Minh Long", {
      expiresAt: new Date(now + SOON_DAYS * DAY_MS).toISOString(),
      callsToday: 3,
      spendTodayUsd: 0.0214,
      lastUsedAt: new Date(now - LATE_USE_HOURS * HOUR_MS).toISOString(),
    }),
    row("Thử nghiệm cũ", { expiresAt: new Date(now - EXPIRED_DAYS_AGO * DAY_MS).toISOString() }),
    row("Key đã thu hồi", {
      revoked: true,
      lastUsedAt: new Date(now - REVOKED_USE_DAYS_AGO * DAY_MS).toISOString(),
    }),
  ];
  if (mode === "many")
    for (let i = 1; i <= MANY_KEYS; i += 1) rows.push(row(`Bên gọi số ${i}`, { callsToday: i }));
  return rows;
}

function rowsOf(orgId: string, agentId: string): Row[] {
  const k = storeKey(orgId, agentId);
  let rows = stores.get(k);
  if (!rows) {
    rows = seed();
    stores.set(k, rows);
  }
  return rows;
}

function viewOf({ key, revokedAt }: Row): McpKey {
  const expired = key.expiresAt !== null && new Date(key.expiresAt).getTime() <= Date.now();
  return { ...key, status: revokedAt ? "revoked" : expired ? "expired" : "active" };
}

type Fields = { field: string; code: string }[];

const fieldError = (field: string, code: string): Fields => [{ field, code }];

function nameProblems(name: string | undefined, creating: boolean): Fields {
  if (name === undefined && !creating) return [];
  const runes = [...(name ?? "").trim()].length;
  if (runes < 1) return fieldError("name", "REQUIRED");
  return runes > NAME_MAX ? fieldError("name", "TOO_LONG") : [];
}

function rateProblems(rate: number | null | undefined): Fields {
  if (rate === undefined || rate === null) return [];
  return Number.isInteger(rate) && rate >= RATE_MIN && rate <= RATE_MAX
    ? []
    : fieldError("ratePerMinute", "OUT_OF_RANGE");
}

const capProblems = (cap: number | null | undefined): Fields =>
  cap === undefined || cap === null || cap > 0 ? [] : fieldError("dailyCapUsd", "OUT_OF_RANGE");

const expiryProblems = (expiresAt: string | null | undefined): Fields =>
  expiresAt && new Date(expiresAt).getTime() <= Date.now() ? fieldError("expiresAt", "PAST") : [];

/** Core's bounds (backend Task 5): name 1..80 runes, rate 1..600, cap above zero, expiry in the future. */
function problems(input: McpKeyInput | McpKeyPatch, creating: boolean): Fields {
  return [
    ...nameProblems(input.name, creating),
    ...rateProblems(input.ratePerMinute),
    ...capProblems(input.dailyCapUsd),
    ...expiryProblems(input.expiresAt),
  ];
}

/** A PATCH changes only the fields it carries; `null` clears a limit or the expiry. */
function applyPatch(target: Row["key"], patch: McpKeyPatch) {
  if (patch.name !== undefined) target.name = patch.name.trim();
  for (const field of ["ratePerMinute", "dailyCapUsd", "expiresAt"] as const)
    if (field in patch) Object.assign(target, { [field]: patch[field] ?? null });
}

const nameTaken = (rows: Row[], name: string, exceptId?: string) =>
  rows.some(
    (r) => !r.revokedAt && r.key.id !== exceptId && r.key.name.toLowerCase() === name.trim().toLowerCase(),
  );

export function listKeys(req: IncomingMessage, res: ServerResponse, orgId: string, agentId: string) {
  if (mode === "error") return sendError(req, res, ErrorCode.INTERNAL_ERROR);
  const items = rowsOf(orgId, agentId).map(viewOf);
  return sendPage(req, res, items, {
    mapData: (page) => ({
      items: page,
      endpointUrl: endpointOf(agentId),
      serverEnabled: mode !== "disabled",
    }),
  });
}

export async function createKey(req: IncomingMessage, res: ServerResponse, orgId: string, agentId: string) {
  const input = await readJson<McpKeyInput>(req);
  if (!input)
    return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "name", code: "REQUIRED" }]);
  if (mode === "disabled") return sendError(req, res, ErrorCode.MCP_SERVER_DISABLED);
  const found = problems(input, true);
  if (found.length) return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, found);
  const rows = rowsOf(orgId, agentId);
  if (nameTaken(rows, input.name)) return sendError(req, res, ErrorCode.MCP_KEY_NAME_CONFLICT);
  if (rows.filter((r) => !r.revokedAt).length >= KEY_LIMIT)
    return sendError(req, res, ErrorCode.MCP_KEY_LIMIT_REACHED);
  const { secret, prefix } = secretOf();
  const created = row(input.name.trim(), {
    keyPrefix: prefix,
    ratePerMinute: input.ratePerMinute ?? null,
    dailyCapUsd: input.dailyCapUsd ?? null,
    expiresAt: input.expiresAt ?? null,
    createdAt: new Date().toISOString(),
  });
  rows.unshift(created);
  return sendData(res, { key: viewOf(created), secret, endpointUrl: endpointOf(agentId) }, HTTP_CREATED);
}

export async function patchKey(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  agentId: string,
  keyId: string,
) {
  const patch = (await readJson<McpKeyPatch>(req)) ?? {};
  const rows = rowsOf(orgId, agentId);
  const found = rows.find((r) => r.key.id === keyId);
  if (!found) return sendError(req, res, ErrorCode.MCP_KEY_NOT_FOUND);
  const bad = problems(patch, false);
  if (bad.length) return sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, bad);
  if (patch.name !== undefined && nameTaken(rows, patch.name, keyId))
    return sendError(req, res, ErrorCode.MCP_KEY_NAME_CONFLICT);
  applyPatch(found.key, patch);
  return sendData(res, viewOf(found));
}

export function revokeKey(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  agentId: string,
  keyId: string,
) {
  const found = rowsOf(orgId, agentId).find((r) => r.key.id === keyId);
  if (!found) return sendError(req, res, ErrorCode.MCP_KEY_NOT_FOUND);
  found.revokedAt ??= new Date().toISOString();
  return sendData(res, viewOf(found));
}

export function resetMcpKeys() {
  stores.clear();
  mode = "ok";
}

/** `POST /__mock/mcp-keys?mode=ok|disabled|error|empty|many`: reachable states for hand and e2e checks; clears the keys. */
export function setMcpKeyMode(next: string | null) {
  stores.clear();
  mode = (["ok", "disabled", "error", "empty", "many"] as const).find((m) => m === next) ?? "ok";
}
