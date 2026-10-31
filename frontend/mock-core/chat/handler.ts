import type { IncomingMessage, ServerResponse } from "node:http";

import { createUIMessageStream, pipeUIMessageStreamToResponse } from "ai";

import { STEER_MAX_RUNES, type ChatMessage, type ChatRequestBody } from "../../features/chat/contract.ts";
import type { RunSummary, SteerRequest } from "../../lib/core/types.ts";
import { ErrorCode } from "../../lib/errors/codes.gen.ts";
import { listAgentsOf } from "../agents.ts";
import { currentUserId } from "../auth.ts";
import { dailyRefusal, exhaustBudget } from "../budget.ts";
import { getConversation, saveConversation } from "../conversations.ts";
import { markUnpriced } from "../inspector.ts";
import { readJson, sendData, sendError, sendErrorDetails, sendFieldError } from "../http.ts";
import { runCapStop, runFailure, runPhaseOne, runPhaseTwo } from "./script.ts";
import { COMPACTED_TURNS, failureCodeOf, RUN_CAP_CODE, scenarioOf } from "./scenarios.ts";
import { RunClock } from "./writer.ts";

const SSE_HEADERS = { "Cache-Control": "no-cache, no-transform" };
const HTTP_ACCEPTED = 202;
/** Core's `CORE_CHAT_STEER_MAX_PENDING`: texts waiting for the run's next step boundary. */
const STEER_MAX_PENDING = 5;
const RUN_BASE = 143;
const RUN_ID_DIGITS = 4;
let runCounter = RUN_BASE;

/**
 * Runs the fake core has seen, by id: Stop and Steer must check the same org and user that began each run.
 * `steers` is the run's pending instruction queue (R17); it drains between stations.
 */
const runs = new Map<
  string,
  { clock: RunClock; status: RunSummary["status"]; orgId: string; userId: string; steers: string[] }
>();

/** `POST /__mock/reset`: forget every run. */
export function resetRuns() {
  runs.clear();
}

function nextRunId() {
  runCounter += 1;
  return `R-${String(runCounter).padStart(RUN_ID_DIGITS, "0")}`;
}

function runOwner(req: IncomingMessage) {
  return currentUserId(req) ?? "";
}

/** The decision the owner made on the pending approval, if the request carries one. */
function approvalDecision(message: ChatMessage): boolean | undefined {
  for (const part of message.parts) {
    if (part.type === "dynamic-tool" && part.state === "approval-responded") return part.approval.approved;
  }
  return undefined;
}

/** History lives server-side (spec §7.1): the browser only sends its newest message. */
function history(orgId: string, chatId: string, incoming: ChatMessage): ChatMessage[] {
  const previous = getConversation(orgId, chatId)?.messages ?? [];
  const index = previous.findIndex((m) => m.id === incoming.id);
  return index === -1 ? [...previous, incoming] : [...previous.slice(0, index), incoming];
}

type Play = {
  writer: Parameters<typeof runPhaseOne>[0];
  clock: RunClock;
  runId: string;
  /** The owner's answer to a pending approval, which resumes the run (phase two). */
  decision: boolean | undefined;
  scenario: ReturnType<typeof scenarioOf>;
  run: { steers: string[] };
};

/** What the scripted run does for this request: resume after an approval, fail, or answer (optionally compacted). */
async function playRun({ writer, clock, runId, decision, scenario, run }: Play) {
  if (decision !== undefined) await runPhaseTwo(writer, clock, runId, decision);
  else if (scenario === "runCap") await runCapStop(writer, clock, runId, RUN_CAP_CODE);
  else if (scenario === "failure") await runFailure(writer, clock, runId, failureCodeOf(scenario) ?? "");
  else {
    const summarizedTurns = scenario === "compaction" ? COMPACTED_TURNS : undefined;
    const regenerate = scenario === "regenerate";
    await runPhaseOne(writer, clock, runId, () => run.steers.splice(0), { summarizedTurns, regenerate });
  }
}

/**
 * D1: checked after validation and before anything is stored, so a refusal starts no run and leaves no conversation
 * behind. Only a message carrying `[mock:budget-daily]` is ever refused (it spends today's budget up, once per
 * reset): the fake core is shared by parallel specs, and their ordinary sends must not meet a daily cap.
 */
function refusedForBudget(
  req: IncomingMessage,
  res: ServerResponse,
  scenario: ReturnType<typeof scenarioOf>,
) {
  if (scenario !== "budgetDaily") return false;
  exhaustBudget();
  const refusal = dailyRefusal();
  if (refusal) sendErrorDetails(req, res, ErrorCode.BUDGET_DAILY_EXCEEDED, refusal);
  return refusal !== undefined;
}

/** How a run ends: stopped by the user, failed by its scenario, or completed. */
function endOf(clock: RunClock, failureCode: string | undefined): Pick<RunSummary, "status" | "errorCode"> {
  if (clock.stopped) return { status: "cancelled", errorCode: "" };
  return failureCode ? { status: "failed", errorCode: failureCode } : { status: "completed", errorCode: "" };
}

/** A new conversation takes the Agent the request names (R12); a stored one keeps its own. Undefined when none is valid. */
function agentFor(orgId: string, body: ChatRequestBody): string | undefined {
  const agentId = getConversation(orgId, body.id)?.agentId ?? body.agentId;
  return agentId && listAgentsOf(orgId).some((a) => a.id === agentId) ? agentId : undefined;
}

export async function chat(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<ChatRequestBody>(req);
  if (!body?.message) {
    sendError(req, res, ErrorCode.VALIDATION_FAILED);
    return;
  }
  const scenario = scenarioOf(body.message);
  if (refusedForBudget(req, res, scenario)) return;
  const agentId = agentFor(orgId, body);
  if (!agentId) {
    sendError(req, res, ErrorCode.AGENT_NOT_FOUND);
    return;
  }
  const clock = new RunClock();
  res.on("close", () => clock.abort());
  const decision = body.message.role === "assistant" ? approvalDecision(body.message) : undefined;
  const runId = body.message.metadata?.runId ?? nextRunId();
  if (scenario === "unpriced") markUnpriced(runId);
  const requestId = req.headers["x-request-id"];
  const run = {
    clock,
    status: "running" as RunSummary["status"],
    orgId,
    userId: runOwner(req),
    steers: [] as string[],
  };
  runs.set(runId, run);
  const originalMessages = history(orgId, body.id, body.message);
  const failureCode = failureCodeOf(scenario);

  const stream = createUIMessageStream<ChatMessage>({
    originalMessages,
    execute: async ({ writer }) => {
      await playRun({ writer, clock, runId, decision, scenario, run });
    },
    onEnd: ({ messages }) => {
      const end = endOf(clock, failureCode);
      run.status = end.status;
      saveConversation(orgId, body.id, agentId, messages, {
        id: runId,
        ...end,
        requestId: typeof requestId === "string" ? requestId : "",
      });
    },
  });
  // `no-transform` stops intermediaries (including Next's gzip on rewrites) from buffering the stream.
  // Real core's SSE handler needs the same header; see the S8 note in the frontend README.
  await pipeUIMessageStreamToResponse({ response: res, stream, headers: SSE_HEADERS });
}

/** Core answers `NOT_FOUND` for a run it does not know in the caller's org and user scope (ruling W6). */
function ownedRun(req: IncomingMessage, orgId: string, runId: string) {
  const run = runs.get(runId);
  return run && run.orgId === orgId && run.userId === currentUserId(req) ? run : undefined;
}

/** `POST /api/v1/orgs/{orgId}/runs/{runId}/stop` (ruling PW-2c1): idempotent `202 {runId, status}`. */
export function stopRun(req: IncomingMessage, res: ServerResponse, orgId: string, runId: string) {
  const run = ownedRun(req, orgId, runId);
  if (!run) {
    sendError(req, res, ErrorCode.NOT_FOUND);
    return;
  }
  if (run.status === "running") {
    run.clock.abort();
    run.status = "cancelled";
  }
  sendData(res, { runId, status: run.status }, HTTP_ACCEPTED);
}

/**
 * `POST /api/v1/orgs/{orgId}/runs/{runId}/steer` (R17): `202 {queued}` while the run runs; a missing, foreign or
 * finished run all answer `RUN_NOT_ACTIVE`, indistinguishably (2b-6 deviation 8).
 */
export async function steerMock(req: IncomingMessage, res: ServerResponse, orgId: string, runId: string) {
  const body = await readJson<SteerRequest>(req);
  const run = ownedRun(req, orgId, runId);
  if (!run || run.status !== "running") {
    sendError(req, res, ErrorCode.RUN_NOT_ACTIVE);
    return;
  }
  const text = typeof body?.text === "string" ? body.text.trim() : "";
  if (text === "" || [...text].length > STEER_MAX_RUNES) {
    sendFieldError(req, res, ErrorCode.VALIDATION_FAILED, [
      { field: "text", code: text === "" ? "REQUIRED" : "TOO_LONG" },
    ]);
    return;
  }
  if (run.steers.length >= STEER_MAX_PENDING) {
    sendError(req, res, ErrorCode.STEER_QUEUE_FULL);
    return;
  }
  run.steers.push(text);
  sendData(res, { queued: true }, HTTP_ACCEPTED);
}
