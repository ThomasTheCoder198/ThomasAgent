import type { IncomingMessage, ServerResponse } from "node:http";

import { createUIMessageStream, pipeUIMessageStreamToResponse } from "ai";

import { STEER_MAX_RUNES, type ChatMessage, type ChatRequestBody } from "../../features/chat/contract.ts";
import type { RunSummary, SteerRequest } from "../../lib/core/types.ts";
import { ErrorCode } from "../../lib/errors/codes.gen.ts";
import { listAgentsOf } from "../agents.ts";
import { actorOf, currentUserId } from "../auth.ts";
import { dailyRefusal, exhaustBudget } from "../budget.ts";
import {
  approvalStateOf,
  closePendingApprovals,
  creatorOf,
  getConversation,
  saveConversation,
  writableBy,
} from "../conversations.ts";
import { markUnpriced } from "../inspector.ts";
import { readJson, requestIdOf, sendData, sendError, sendErrorDetails, sendFieldError } from "../http.ts";
import { runCapStop, runFailure, runPhaseOne, runPhaseTwo, type Resume } from "./script.ts";
import { COMPACTED_TURNS, failureCodeOf, RUN_CAP_CODE, scenarioOf } from "./scenarios.ts";
import { RunClock } from "./writer.ts";
import { runConnectRefresh, runWidgets } from "./widgets.ts";
import { runMcp } from "./mcp.ts";
import { runExternalSources } from "./external-sources.ts";
import { attachedOrRefused, resolveAttachments, runAttachmentAnswer } from "./attachments.ts";
import type { ChatAttachment } from "../../lib/core/types.ts";

const SSE_HEADERS = {
  "Cache-Control": "no-cache, no-transform",
  "Content-Type": "text/event-stream; charset=utf-8",
};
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
  {
    clock: RunClock;
    status: RunSummary["status"];
    orgId: string;
    chatId: string;
    userId: string;
    steers: string[];
  }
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

/** The owner's answer to a pending approval, as the continuation request carries it (index R3). */
type Decision = { approved: boolean } & Resume;

function approvalDecision(message: ChatMessage): Decision | undefined {
  for (const part of message.parts) {
    if (part.type === "dynamic-tool" && part.state === "approval-responded") {
      const { id, approved, reason } = part.approval;
      return { approved, approvalId: id, reason, callId: part.toolCallId, messageId: message.id };
    }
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
  decision: Decision | undefined;
  scenario: ReturnType<typeof scenarioOf>;
  run: { steers: string[] };
  /** The message's attachments (M5): a message with files gets an answer that cites them. */
  files: ChatAttachment[];
};

/**
 * What the scripted run does for this request: resume after an approval, fail, or answer (optionally compacted).
 * True when the run ended parked on an approval sign, which is how an ordinary scripted run always ends.
 */
async function playRun({ writer, clock, runId, decision, scenario, run }: Play): Promise<boolean> {
  if (decision !== undefined) {
    const { approved, ...resume } = decision;
    await runPhaseTwo(writer, clock, runId, approved, resume);
    return false;
  }
  const widgetRun = widgetScenarios[scenario as keyof typeof widgetScenarios];
  if (widgetRun) await widgetRun(writer, clock, runId);
  else if (isExternalSourcesScenario(scenario))
    await runExternalSources(writer, clock, runId, scenario === "composioUnavailable");
  else if (scenario === "mcp" || scenario === "mcpUnavailable")
    await runMcp(writer, clock, runId, scenario === "mcpUnavailable");
  else if (scenario === "runCap") await runCapStop(writer, clock, runId, RUN_CAP_CODE);
  else if (scenario === "failure") await runFailure(writer, clock, runId, failureCodeOf(scenario) ?? "");
  else {
    const summarizedTurns = scenario === "compaction" ? COMPACTED_TURNS : undefined;
    const regenerate = scenario === "regenerate";
    return runPhaseOne(writer, clock, runId, () => run.steers.splice(0), { summarizedTurns, regenerate });
  }
  return false;
}

async function playAttachments({ writer, clock, runId, files }: Play) {
  await runAttachmentAnswer(writer, clock, runId, files);
  return false;
}

function isExternalSourcesScenario(scenario: string | undefined) {
  return scenario === "externalSources" || scenario === "composioUnavailable";
}

const widgetScenarios = { widgets: runWidgets, connectRefresh: runConnectRefresh };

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

/** How a run ends: stopped by the user, failed by its scenario, parked on an approval, or completed. */
function endOf(
  clock: RunClock,
  failureCode: string | undefined,
  parked: boolean,
): Pick<RunSummary, "status" | "errorCode"> {
  if (clock.stopped) return { status: "cancelled", errorCode: "" };
  if (failureCode) return { status: "failed", errorCode: failureCode };
  return { status: parked ? "awaiting_approval" : "completed", errorCode: "" };
}

/** A new conversation takes the Agent the request names (R12); a stored one keeps its own. Undefined when none is valid. */
function agentFor(orgId: string, body: ChatRequestBody): string | undefined {
  const agentId = getConversation(orgId, body.id)?.agentId ?? body.agentId;
  return agentId && listAgentsOf(orgId).some((a) => a.id === agentId) ? agentId : undefined;
}

type Begin = {
  req: IncomingMessage;
  orgId: string;
  body: ChatRequestBody;
  decision: Decision | undefined;
  clock: RunClock;
};

/** What starting this request's run does first: close what it replaces, pick its id and record it. */
function beginRun({ req, orgId, body, decision, clock }: Begin) {
  // A new message begins a run: core closes every approval still waiting, as superseded (R5).
  if (body.message.role === "user") closePendingApprovals(orgId, body.id, "superseded", "cancelled");
  // A continuation is a new run of its own; the parked one it resumes is `resumed`, not completed (R1).
  const parentRun = decision ? body.message.metadata?.runId : undefined;
  const runId = decision ? nextRunId() : (body.message.metadata?.runId ?? nextRunId());
  const parent = parentRun ? runs.get(parentRun) : undefined;
  if (parent) parent.status = "resumed";
  const run = {
    clock,
    status: "running" as RunSummary["status"],
    orgId,
    chatId: body.id,
    userId: runOwner(req),
    steers: [] as string[],
  };
  runs.set(runId, run);
  return { runId, run };
}

/**
 * The Agent a send goes to, or undefined after the refusal is written. Only the creator chats in a conversation (the
 * admin included): core answers as if another user's conversation did not exist.
 */
function writableAgentOrRefused(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  body: ChatRequestBody,
): string | undefined {
  if (!writableBy(orgId, body.id, actorOf(req))) {
    sendError(req, res, ErrorCode.CONVERSATION_NOT_FOUND);
    return undefined;
  }
  const agentId = agentFor(orgId, body);
  if (!agentId) sendError(req, res, ErrorCode.AGENT_NOT_FOUND);
  return agentId;
}

export async function chat(req: IncomingMessage, res: ServerResponse, orgId: string) {
  const body = await readJson<ChatRequestBody>(req);
  if (!body?.message) {
    sendError(req, res, ErrorCode.VALIDATION_FAILED);
    return;
  }
  const scenario = scenarioOf(body.message);
  if (refusedForBudget(req, res, scenario)) return;
  const files = attachedOrRefused(req, res, resolveAttachments(orgId, body.id, body.message));
  if (!files) return;
  const agentId = writableAgentOrRefused(req, res, orgId, body);
  if (!agentId) return;
  const actor = actorOf(req);
  const clock = new RunClock();
  res.on("close", () => clock.abort());
  const decision = body.message.role === "assistant" ? approvalDecision(body.message) : undefined;
  if (decision && !decisionIsOpen(req, res, orgId, body, decision)) return;
  const { runId, run } = beginRun({ req, orgId, body, decision, clock });
  if (scenario === "unpriced") markUnpriced(runId);
  const requestId = req.headers["x-request-id"];
  const originalMessages = history(orgId, body.id, body.message);
  const failureCode = failureCodeOf(scenario);
  let parked = false;

  const stream = createUIMessageStream<ChatMessage>({
    originalMessages,
    execute: async ({ writer }) => {
      const play = { writer, clock, runId, decision, scenario, run, files };
      // A message with files gets the answer that cites them (M5); every other run follows its scenario.
      parked = files.length > 0 ? await playAttachments(play) : await playRun(play);
    },
    onEnd: ({ messages }) => {
      const end = endOf(clock, failureCode, parked);
      run.status = end.status;
      saveConversation(
        orgId,
        body.id,
        agentId,
        messages,
        {
          id: runId,
          ...end,
          requestId: typeof requestId === "string" ? requestId : "",
        },
        creatorOf(actor),
      );
    },
  });
  // `no-transform` stops intermediaries (including Next's gzip on rewrites) from buffering the stream.
  // Real core's SSE handler needs the same header; see the S8 note in the frontend README.
  await pipeUIMessageStreamToResponse({ response: res, stream, headers: SSE_HEADERS });
}

/**
 * Core consumes a decision only while its approval is open: one answered in another tab, expired, stopped or
 * replaced is `TOOL_APPROVAL_CLOSED` (409), and an id it never issued is `TOOL_APPROVAL_NOT_FOUND` (R3, R4).
 */
function decisionIsOpen(
  req: IncomingMessage,
  res: ServerResponse,
  orgId: string,
  body: ChatRequestBody,
  decision: Decision,
) {
  const state = approvalStateOf(orgId, body.id, body.message.id, decision.approvalId ?? "");
  if (state === "open") return true;
  sendError(
    req,
    res,
    state === "closed" ? ErrorCode.TOOL_APPROVAL_CLOSED : ErrorCode.TOOL_APPROVAL_NOT_FOUND,
  );
  return false;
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
  } else if (run.status === "awaiting_approval") {
    // Stop on a parked run cancels it and closes its approvals (R4).
    closePendingApprovals(orgId, run.chatId, "stopped", "cancelled");
    run.status = "cancelled";
  }
  // Idempotent like core: a run another tab already resumed or finished answers 202 with its stored status; the id
  // header is core's echo on every answer, and the UI quotes it when it explains that the sign was already handled.
  sendData(res, { runId, status: run.status }, HTTP_ACCEPTED, { "X-Request-Id": requestIdOf(req) });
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
