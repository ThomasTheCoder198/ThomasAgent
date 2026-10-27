import type { IncomingMessage, ServerResponse } from "node:http";

import type { InspectedStep, RunInspection } from "../lib/core/types.ts";
import { ErrorCode } from "../lib/errors/codes.gen.ts";
import { mockConfig } from "./config.ts";
import {
  CHAT_MODEL,
  LEGACY_STEPS,
  REWRITE_STEP,
  REWRITE_TRACE_ID,
  RUN_DURATION_MS,
  RUN_START,
  STANDARD_STEPS,
  TRACE_OF_SUFFIX,
  type Template,
} from "./fixtures/inspector.ts";
import { sendData, sendError } from "./http.ts";
import { findOrg } from "./orgs.ts";

/**
 * `GET /api/v1/orgs/{orgId}/runs/{runId}/inspector`: a synthetic record for any run id the scripted chat hands out
 * (`R-0142` is the seeded one). Three kinds of run, because the UI must render all of them:
 * - standard: priced steps, Phoenix links on the KB tools, detail on every step;
 * - unpriced (`[mock:unpriced]` in the question): a retried search with a rewrite step and a model call nobody
 *   could price, so the cost reads "chưa rõ chi phí" and the run's `unpricedCalls` is 1;
 * - legacy (`R-0001`): a run from before M4, with no detail, no ledger rows and no link.
 */
const RUN_ID = /^R-\d{4}$/;
const LEGACY_RUN = "R-0001";
const CONVERSATION_ID = "c-hoan-tien-2026";
const SCALE = 1_000_000;
const UNPRICED_ATTEMPTS = 2;

type Variant = "standard" | "unpriced";
const marked = new Map<string, Variant>();

/** The chat handler calls this when a question asks for the unpriced scenario. */
export function markUnpriced(runId: string) {
  marked.set(runId, "unpriced");
}

/** `POST /__mock/reset`. */
export function resetInspector() {
  marked.clear();
}

const round = (usd: number) => Math.round(usd * SCALE) / SCALE;

/** The retried search pushes everything after the first search back by the rewrite's own time. */
function withRewrite(templates: Template[]): Template[] {
  const shifted = templates.map((t) =>
    t.at >= REWRITE_STEP.at ? { ...t, at: t.at + REWRITE_STEP.durationMs } : t,
  );
  return [...shifted, REWRITE_STEP].sort((a, b) => a.at - b.at);
}

/** One model call with no provider cost and no price row: the ledger has the row, the cost is unknown (R3). */
function withUnpricedModel(templates: Template[]): Template[] {
  const last = templates.findLastIndex((t) => t.kind === "model");
  return templates.map((t, index) =>
    index === last ? { ...t, costUsd: null, costSource: "unknown" as const, attempts: UNPRICED_ATTEMPTS } : t,
  );
}

function stepOf(runId: string, template: Template, step: number, legacy: boolean): InspectedStep {
  const { at, toolSuffix, ...rest } = template;
  const ragxTraceId =
    template.kind === "rewrite" ? REWRITE_TRACE_ID : toolSuffix ? TRACE_OF_SUFFIX[toolSuffix] : undefined;
  const detail =
    legacy || !toolSuffix
      ? rest.detail
      : { toolCallId: `${runId}-${toolSuffix}`, ...(ragxTraceId ? { ragxTraceId } : {}) };
  const link = ragxTraceId && mockConfig.phoenixUrl && !legacy;
  return {
    ...rest,
    step,
    detail,
    startedAt: new Date(Date.parse(RUN_START) + at).toISOString(),
    traceUrl: link ? `${mockConfig.phoenixUrl}/redirects/traces/${ragxTraceId}` : "",
  };
}

function inspectionOf(runId: string): RunInspection {
  const legacy = runId === LEGACY_RUN;
  const unpriced = !legacy && marked.get(runId) === "unpriced";
  const templates = legacy
    ? LEGACY_STEPS
    : unpriced
      ? withUnpricedModel(withRewrite(STANDARD_STEPS))
      : STANDARD_STEPS;
  const steps = templates.map((template, index) => stepOf(runId, template, index + 1, legacy));
  const priced = steps.flatMap((s) => (s.costUsd === null ? [] : [s.costUsd]));
  const duration = RUN_DURATION_MS + (unpriced ? REWRITE_STEP.durationMs : 0);
  return {
    run: {
      id: runId,
      conversationId: CONVERSATION_ID,
      assistantMessageId: `${runId}-a`,
      status: "completed",
      route: "kb",
      modelRef: CHAT_MODEL,
      errorCode: "",
      inputTokens: steps.reduce((sum, s) => sum + s.inputTokens, 0),
      outputTokens: steps.reduce((sum, s) => sum + s.outputTokens, 0),
      costUsd: priced.length === 0 ? null : round(priced.reduce((sum, usd) => sum + usd, 0)),
      startedAt: RUN_START,
      finishedAt: new Date(Date.parse(RUN_START) + duration).toISOString(),
      requestId: legacy ? "" : `req_${runId.toLowerCase()}-mock`,
    },
    steps,
    unpricedCalls: unpriced ? 1 : 0,
  };
}

export function getInspector(req: IncomingMessage, res: ServerResponse, orgId: string, runId: string) {
  // Another org's run, an unknown id and a malformed one are all the same 404, like core.
  if (!findOrg(orgId) || !RUN_ID.test(runId)) {
    sendError(req, res, ErrorCode.NOT_FOUND);
    return;
  }
  sendData(res, inspectionOf(runId));
}
