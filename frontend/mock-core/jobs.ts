import { randomUUID } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type {
  DeadLetter,
  DeadLetterReplay,
  DeadLetterSource,
  DeadLetterSourceList,
  IngestSummary,
} from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { REQUEST_ID_PATTERN } from "../lib/api/request-id.ts";
import {
  CORE_SOURCE,
  seededDeadLetters,
  SEEDED_INGEST_COUNTS,
  SEEDED_OLDEST_PENDING,
  SOURCES,
} from "./fixtures/dead-letters.ts";
import { readJson, sendData, sendError, sendFieldError, sendNoContent, sendUnavailable } from "./http.ts";
import { DEMO_ORG_ID, DOWN_SUFFIX, findOrg } from "./orgs.ts";

/**
 * The org's Jobs API (M4.2-4), in memory. Only the demo org and an org whose name ends in `!down` start with failed
 * jobs; any other org lists none. An org named `...!down` has its ragx down: every ragx source of the listing is
 * `unavailable` with a request id (core's own source still answers, HTTP 200), a mutation on a ragx entry is the
 * 503 `INTERNAL_ERROR` core gives when ragx fails, and the ingest summary is that 503 too. Core entries are
 * discard-only: replaying one is 409 `DEAD_LETTER_NOT_REPLAYABLE` before ragx is ever called.
 */
const stores = new Map<string, DeadLetter[]>();

/** `POST /__mock/reset?jobs=1`, and the unscoped reset. */
export function resetJobs() {
  stores.clear();
}

const isDown = (orgId: string) => findOrg(orgId)?.name.endsWith(DOWN_SUFFIX) === true;
const isRagx = (source: DeadLetterSource) => source !== CORE_SOURCE;
const isSource = (value: string): value is DeadLetterSource => (SOURCES as string[]).includes(value);

function storeOf(orgId: string): DeadLetter[] {
  const existing = stores.get(orgId);
  if (existing) return existing;
  const seeded = orgId === DEMO_ORG_ID || isDown(orgId) ? seededDeadLetters() : [];
  stores.set(orgId, seeded);
  return seeded;
}

function requestIdOf(req: IncomingMessage): string {
  const sent = req.headers["x-request-id"];
  return typeof sent === "string" && REQUEST_ID_PATTERN.test(sent) ? sent : `req_${randomUUID()}`;
}

/** The org the path names, or a 404 already sent. */
function orgOrNotFound(req: IncomingMessage, res: ServerResponse, orgId: string): boolean {
  if (findOrg(orgId)) return true;
  sendError(req, res, ErrorCode.NOT_FOUND);
  return false;
}

function listOf(req: IncomingMessage, orgId: string): DeadLetterSourceList[] {
  const entries = storeOf(orgId);
  const down = isDown(orgId);
  return SOURCES.map((source): DeadLetterSourceList => {
    if (down && isRagx(source))
      return { source, status: "unavailable", requestId: requestIdOf(req), entries: [] };
    // Newest first, like core.
    const own = entries.filter((e) => e.source === source).sort((a, b) => b.entryId.localeCompare(a.entryId));
    return { source, status: "ok", entries: own };
  });
}

export function listDeadLetters(req: IncomingMessage, res: ServerResponse, orgId: string) {
  if (orgOrNotFound(req, res, orgId)) sendData(res, listOf(req, orgId));
}

export async function replayDeadLetters(req: IncomingMessage, res: ServerResponse, orgId: string) {
  if (!orgOrNotFound(req, res, orgId)) return;
  const body = await readJson<DeadLetterReplay>(req);
  if (!body || !isSource(body.source) || body.entryIds === undefined) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [{ field: "source", code: "INVALID" }]);
    return;
  }
  if (!isRagx(body.source)) {
    sendError(req, res, ErrorCode.DEAD_LETTER_NOT_REPLAYABLE);
    return;
  }
  if (isDown(orgId)) {
    sendUnavailable(req, res);
    return;
  }
  const store = storeOf(orgId);
  const wanted = body.entryIds;
  const inSource = store.filter((e) => e.source === body.source);
  // Replaying an entry that is gone (two tabs, a double click) is ragx's DEAD_LETTER_NOT_FOUND; nothing moves.
  if (wanted !== null && wanted.some((id) => !inSource.some((e) => e.entryId === id))) {
    sendError(req, res, ErrorCode.DEAD_LETTER_NOT_FOUND);
    return;
  }
  const moved = inSource.filter((e) => wanted === null || wanted.includes(e.entryId));
  stores.set(
    orgId,
    store.filter((e) => !moved.includes(e)),
  );
  sendData(res, { replayed: moved.length });
}

export function discardDeadLetter(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  source: string,
  entryId: string,
) {
  if (!orgOrNotFound(req, res, orgId)) return;
  if (!isSource(source)) {
    sendError(req, res, ErrorCode.DEAD_LETTER_NOT_FOUND);
    return;
  }
  if (isRagx(source) && isDown(orgId)) {
    sendUnavailable(req, res);
    return;
  }
  const store = storeOf(orgId);
  const found = store.find((e) => e.source === source && e.entryId === entryId);
  if (!found) {
    sendError(req, res, ErrorCode.DEAD_LETTER_NOT_FOUND);
    return;
  }
  stores.set(
    orgId,
    store.filter((e) => e !== found),
  );
  sendNoContent(res);
}

export function getIngestSummary(req: IncomingMessage, res: ServerResponse, orgId: string) {
  if (!orgOrNotFound(req, res, orgId)) return;
  if (isDown(orgId)) {
    sendUnavailable(req, res);
    return;
  }
  const seeded = orgId === DEMO_ORG_ID;
  const summary: IngestSummary = seeded
    ? { byStatus: { ...SEEDED_INGEST_COUNTS }, oldestPendingAt: SEEDED_OLDEST_PENDING }
    : { byStatus: {}, oldestPendingAt: null };
  sendData(res, summary);
}
