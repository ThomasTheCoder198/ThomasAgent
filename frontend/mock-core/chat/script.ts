import type { ProviderMetadata } from "ai";

import type { RunUsage } from "../../features/chat/contract.ts";
import type { KbReadSectionOutput, KbSearchOutput, SearchResult } from "../../lib/ragx/types.ts";
import { pacing } from "../config.ts";
import { citations, KB, refundScript } from "../fixtures/refund-policy.ts";
import {
  finishTool,
  runTool,
  startTool,
  streamReasoning,
  streamText,
  type RunClock,
  type Writer,
} from "./writer.ts";

/**
 * The scripted agent run behind every mock chat. Phase one thinks, searches the KB, cites and answers,
 * then stops at a risky Linear call waiting for approval; phase two finishes after the owner decides.
 */
const KB_META = { line: "kb", source: KB.name } as const;
const LINEAR_META = { line: "mcp", source: refundScript.linear.source } as const;
const USAGE = {
  inputTokens: 2_914,
  outputTokens: 568,
  costUsd: 0.0061,
  ttftMs: 820,
  contextWindow: 200_000,
} as const;
const RUN_DURATION_MS = 4_100;
/** The citation check's doubt about the flagged claim (O4); only its flag matters to the UI. */
const FLAG_PROBABILITY = 0.18;
const FLAGGED_SOURCE = "S3";

/** What ragx's `kb_search` returns for a fixture citation (the Q8 payload, numbered run-wide). */
function toResult(c: (typeof citations)[number]): SearchResult {
  const { locator } = c;
  return {
    source: Number(c.sourceId.slice(1)),
    chunkId: `${c.sourceId}-chunk`,
    fileId: c.documentId,
    fileName: c.fileName,
    fileVersion: locator.fileVersion ?? 1,
    nodeId: `n-${c.documentId}`,
    section: locator.section,
    pageStart: locator.pageStart,
    pageEnd: locator.pageEnd,
    score: locator.score,
    blocks: [],
  };
}

/** `providerMetadata` is JSON on the wire; the locator's open-ended `locators` need the round trip to type as such. */
function thomasMetadata(value: unknown): ProviderMetadata {
  return { thomas: JSON.parse(JSON.stringify(value)) };
}

/** Texts the owner steered in since the last look, in order; the handler owns the queue (R17). */
export type SteerDrain = () => string[];
const noSteer: SteerDrain = () => [];

async function relaySteers(writer: Writer, runId: string, drain: SteerDrain, sent: { count: number }) {
  for (const text of drain()) {
    sent.count += 1;
    writer.write({ type: "data-steer", id: `${runId}-steer-${sent.count}`, data: { text } });
  }
}

function linearCall(runId: string, callId = `${runId}-linear`) {
  const { title, input } = refundScript.linear;
  return { id: callId, name: "linear_create_issue", title, meta: LINEAR_META, input };
}

type Step = {
  writer: Writer;
  clock: RunClock;
  runId: string;
  steers: () => Promise<void>;
  /** The answer is followed by a regenerated version (M6 measure 4). */
  regenerate: boolean;
};

/** Each step returns false once the browser hung up, which ends the run where it stands. */
const think = (id: string, text: string) => (c: Step) =>
  streamReasoning(c.writer, c.clock, `${c.runId}-${id}`, text, pacing.reasoningWord);

async function searchKb(c: Step) {
  const call = {
    id: `${c.runId}-kb1`,
    name: "kb_search",
    meta: KB_META,
    input: { query: refundScript.kbQuery },
  };
  const found: KbSearchOutput = { results: citations.map(toResult), insufficientEvidence: false };
  const ok = await runTool(c.writer, c.clock, call, found, pacing.kbSearch);
  await c.steers();
  return ok && (await c.clock.wait(pacing.betweenStations));
}

async function readSection(c: Step) {
  const { nodeId, section, fileName } = refundScript.readSection;
  const call = { id: `${c.runId}-kb2`, name: "kb_read_section", meta: KB_META, input: { nodeId } };
  const output: KbReadSectionOutput = {
    nodeId,
    fileId: citations[1]?.documentId ?? "",
    fileName,
    title: section,
    path: [],
    blocks: [],
    truncated: false,
  };
  const ok = await runTool(c.writer, c.clock, call, output, pacing.kbRead);
  await c.steers();
  return ok && (await c.clock.wait(pacing.betweenStations));
}

function writeSources(writer: Writer) {
  for (const cite of citations) {
    writer.write({
      type: "source-document",
      sourceId: cite.sourceId,
      mediaType: "application/pdf",
      title: cite.title,
      filename: cite.fileName,
      providerMetadata: thomasMetadata(cite.locator),
    });
  }
}

async function answer(c: Step) {
  writeSources(c.writer);
  await c.steers();
  if (!(await streamText(c.writer, c.clock, `${c.runId}-t1`, refundScript.answer, pacing.textWord)))
    return false;
  const flag = { sourceId: FLAGGED_SOURCE, claim: refundScript.flaggedClaim, probability: FLAG_PROBABILITY };
  c.writer.write({ type: "data-citations", id: `${c.runId}-cite`, data: { flags: [flag] } });
  if (c.regenerate) {
    c.writer.write({
      type: "data-citation-regenerated",
      id: `${c.runId}-regenerated`,
      data: { ofMessageId: c.runId, text: refundScript.regenerated, flagsBefore: 1, flagsAfter: 0 },
    });
  }
  return true;
}

/** Scenario knobs a test can ask the scripted run for; none is set for an ordinary question. */
export type RunOptions = {
  /** O1: the run starts by saying how many earlier turns were summarized. */
  summarizedTurns?: number;
  /** M6 measure 4: after the flag, the run sends the answer written again. */
  regenerate?: boolean;
};

export async function runPhaseOne(
  writer: Writer,
  clock: RunClock,
  runId: string,
  drainSteer: SteerDrain = noSteer,
  options: RunOptions = {},
): Promise<boolean> {
  writer.write({ type: "start", messageMetadata: { runId } });
  if (options.summarizedTurns !== undefined) {
    writer.write({
      type: "data-compaction",
      id: `${runId}-compaction`,
      data: { summarizedTurns: options.summarizedTurns },
    });
  }
  const sent = { count: 0 };
  const ctx: Step = {
    writer,
    clock,
    runId,
    steers: () => relaySteers(writer, runId, drainSteer, sent),
    regenerate: options.regenerate === true,
  };
  if (!(await clock.wait(pacing.firstChunk))) return false;
  const steps = [
    think("r1", refundScript.reasoningPlan),
    searchKb,
    readSection,
    think("r2", refundScript.reasoningCompose),
    answer,
  ];
  for (const step of steps) if (!(await step(ctx))) return false;
  const linear = linearCall(runId);
  startTool(writer, linear);
  writer.write({ type: "tool-approval-request", approvalId: `${runId}-approval`, toolCallId: linear.id });
  writer.write({ type: "finish" });
  return true;
}

/** A run that fails mid-way: core's `error` part carries only the catalog code (Q9). */
export async function runFailure(writer: Writer, clock: RunClock, runId: string, code: string) {
  writer.write({ type: "start", messageMetadata: { runId } });
  if (!(await clock.wait(pacing.firstChunk))) return false;
  writer.write({ type: "error", errorText: code });
  return true;
}

/**
 * D2: a run that reached its per-run cost cap after a step that only called a tool. What streamed is kept (the KB
 * search and its sources) but no answer text exists, and core's `error` part ends the run with the catalog code.
 */
export async function runCapStop(writer: Writer, clock: RunClock, runId: string, code: string) {
  writer.write({ type: "start", messageMetadata: { runId } });
  const ctx: Step = { writer, clock, runId, steers: async () => undefined, regenerate: false };
  if (!(await clock.wait(pacing.firstChunk))) return false;
  for (const step of [think("r1", refundScript.reasoningPlan), searchKb])
    if (!(await step(ctx))) return false;
  writeSources(writer);
  writer.write({ type: "error", errorText: code });
  return true;
}

/** What the continuation needs from the browser's decision: it resumes the parked call, in the parked message. */
export type Resume = {
  /** The assistant message the continuation writes into (core: the same message id as the parked run). */
  messageId?: string;
  /** The parked call, whose id the first run chose; the continuation run has an id of its own. */
  callId?: string;
  approvalId?: string;
  reason?: string;
};

/**
 * Core's continuation shape (index R1/R3): `start` with the same `messageId`, the decision as
 * `tool-approval-response`, then the tool's output or `tool-output-denied`, then the rest of the answer.
 */
export async function runPhaseTwo(
  writer: Writer,
  clock: RunClock,
  runId: string,
  approved: boolean,
  resume: Resume = {},
) {
  writer.write({ type: "start", messageId: resume.messageId, messageMetadata: { runId } });
  const linear = linearCall(runId, resume.callId);
  writer.write({
    type: "tool-approval-response",
    approvalId: resume.approvalId ?? `${runId}-approval`,
    approved,
    reason: resume.reason,
  });
  if (approved) {
    if (!(await clock.wait(pacing.toolCall))) return false;
    finishTool(writer, linear, refundScript.linear.output, pacing.toolCall);
  } else {
    writer.write({ type: "tool-output-denied", toolCallId: linear.id });
  }
  const closing = approved ? refundScript.afterApproval : refundScript.afterDenial;
  if (!(await streamText(writer, clock, `${runId}-t2`, closing, pacing.textWord))) return false;
  const usage: RunUsage = { runId, ...USAGE, durationMs: RUN_DURATION_MS };
  writer.write({ type: "data-usage", id: `${runId}-usage`, data: usage });
  writer.write({ type: "finish" });
  return true;
}
