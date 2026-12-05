/**
 * The pure side of the Inspector: where a step sits on the run's time scale, what its cost reads as, and the typed
 * view of the loosely-typed `detail` (metadata only, R7) and of the tool part it joins (by `toolCallId`).
 * Every parser narrows with guards, because both come over the wire as free-form JSON.
 */
import type { Line } from "@/components/lines";
import { KB_TOOL_NAMES } from "@/features/chat/contract";
import type { ToolStation } from "@/features/chat/run-view";
import type { Locale } from "@/i18n/config";
import type { InspectedStep, RunInspection } from "@/lib/core/types";
import { errorDefinitions, type ErrorCode } from "@/lib/errors/codes.gen";
import { PERCENT } from "@/lib/format";

type Record_ = Record<string, unknown>;
const isRecord = (value: unknown): value is Record_ =>
  typeof value === "object" && value !== null && !Array.isArray(value);
const num = (value: unknown): number | undefined => (typeof value === "number" ? value : undefined);
const str = (value: unknown): string | undefined => (typeof value === "string" ? value : undefined);

export type Timeline = {
  originMs: number;
  spanMs: number;
};

/** The run's own start and finish, widened to cover any step that falls outside them (clock skew, an open run). */
export function timelineOf({ run, steps }: RunInspection): Timeline {
  const starts = [Date.parse(run.startedAt), ...steps.map((s) => Date.parse(s.startedAt))];
  const ends = [
    ...(run.finishedAt ? [Date.parse(run.finishedAt)] : []),
    ...steps.map((s) => Date.parse(s.startedAt) + s.durationMs),
  ];
  const originMs = Math.min(...starts);
  const endMs = Math.max(originMs, ...ends);
  // A run with nothing to measure still divides by something.
  return { originMs, spanMs: Math.max(endMs - originMs, 1) };
}

const clampPercent = (value: number) => Math.min(Math.max(value, 0), PERCENT);

/** Offset and width of a step's bar as percentages of the run; the bar never runs past the right edge. */
export function barOf(step: InspectedStep, { originMs, spanMs }: Timeline) {
  const left = clampPercent(((Date.parse(step.startedAt) - originMs) / spanMs) * PERCENT);
  const width = Math.min((step.durationMs / spanMs) * PERCENT, PERCENT - left);
  return { left, width };
}

export const offsetMs = (step: InspectedStep, { originMs }: Timeline) =>
  Math.max(Date.parse(step.startedAt) - originMs, 0);

export type StepCostView =
  { kind: "none" } | { kind: "unknown" } | { kind: "priced"; usd: number } | { kind: "mixed"; usd: number };

/**
 * R3/D6: a step with no ledger row has no cost to state ("–"); a row nobody could price is "unknown", never
 * $0.00; a priced zero (a free model with a price row) is a real zero, shown at the ledger's precision.
 */
export function stepCostOf(step: InspectedStep): StepCostView {
  if (step.costSource === "unknown") return { kind: "unknown" };
  if (step.costUsd == null) return { kind: "none" }; // absent for a member without usage.read
  return step.costSource === "mixed"
    ? { kind: "mixed", usd: step.costUsd }
    : { kind: "priced", usd: step.costUsd };
}

/** The whole run's cost: null with unpriced calls is "unknown" (the ledger has them), null otherwise is "–". */
export function runCostOf({ run, unpricedCalls }: RunInspection): StepCostView {
  if (run.costUsd != null)
    return unpricedCalls > 0 ? { kind: "mixed", usd: run.costUsd } : { kind: "priced", usd: run.costUsd };
  return unpricedCalls > 0 ? { kind: "unknown" } : { kind: "none" };
}

/** Tools the model called on the KB share one line; any other tool is told apart by the part it joins, else Apps. */
export function lineOfStep(step: InspectedStep, station: ToolStation | undefined): Line {
  if (step.kind === "rewrite") return rewriteKindOf(step.detail) === "followup" ? "model" : "kb";
  if (step.kind !== "tool") return "model";
  if (station) return station.line;
  return isKbTool(step.name) ? "kb" : "app";
}

/** The two rewrites core records under kind `rewrite`; a run from before the follow-up rewrite has no `detail.kind`. */
export type RewriteKind = "followup" | "corrective";
export function rewriteKindOf(detail: InspectedStep["detail"]): RewriteKind | undefined {
  return detail.kind === "followup" || detail.kind === "corrective" ? detail.kind : undefined;
}

/** The model call that wrote a flagged answer again (M6 measure 4); an ordinary model step has no such marker. */
export const regenerateOf = (step: InspectedStep) => step.kind === "model" && step.detail.regenerate === true;

/** The `inspector.kind.*` message of a step: the two rewrites and the regeneration get their own names, every other kind its own. */
export function kindLabelKey(step: InspectedStep): InspectedStep["kind"] | RewriteKind | "regenerate" {
  if (regenerateOf(step)) return "regenerate";
  return (step.kind === "rewrite" && rewriteKindOf(step.detail)) || step.kind;
}

/** True when chat.fast judged the question already standalone, so no hint was added. */
export const followUpStandaloneOf = (detail: InspectedStep["detail"]) => detail.standalone === true;

const isKbTool = (name: string) => (KB_TOOL_NAMES as readonly string[]).includes(name);

export function callIdOf(detail: InspectedStep["detail"]): string | undefined {
  return str(detail.toolCallId);
}

/** The tool part a tool or rewrite step belongs to; core and the stream use the same `toolCallId`. */
export function stationOf(step: InspectedStep, stations: readonly { kind: string; id: string }[]) {
  const id = callIdOf(step.detail);
  if (id === undefined) return undefined;
  return stations.find((s): s is ToolStation => s.kind === "tool" && s.id === id);
}

/** Unknown routes stay generic so future server codes never leak into user-facing copy. */
export function routeLabelKey(route: string | undefined) {
  switch (route) {
    case "kb":
      return "routes.kb";
    case "smalltalk":
      return "routes.smalltalk";
    case "tool":
      return "routes.tool";
    case "out_of_scope":
      return "routes.outOfScope";
    default:
      return "routes.unknown";
  }
}

export type RouterDetail = { route: string | undefined; confidence: number | undefined; calibrated: boolean };
export function routerDetailOf(detail: InspectedStep["detail"]): RouterDetail {
  return {
    route: str(detail.route),
    confidence: num(detail.confidence),
    calibrated: detail.calibrated === true,
  };
}

export type ModelDetail = {
  prompt: { system: number; history: number; summary: number } | undefined;
  toolsOffered: string[];
};
export function modelDetailOf(detail: InspectedStep["detail"]): ModelDetail {
  const runes = detail.promptRunes;
  const prompt =
    isRecord(runes) && num(runes.system) !== undefined
      ? { system: num(runes.system) ?? 0, history: num(runes.history) ?? 0, summary: num(runes.summary) ?? 0 }
      : undefined;
  const offered = Array.isArray(detail.toolsOffered)
    ? detail.toolsOffered.filter((t) => typeof t === "string")
    : [];
  return { prompt, toolsOffered: offered };
}

export function citationCheckOf(
  detail: InspectedStep["detail"],
): { pairs: number; flagged: number } | undefined {
  const pairs = num(detail.pairs);
  return pairs === undefined ? undefined : { pairs, flagged: num(detail.flagged) ?? 0 };
}

export const compactionOf = (detail: InspectedStep["detail"]) => num(detail.summarizedTurns);

export type Chunk = {
  key: string;
  fileName: string;
  section: string[];
  page: number | null;
  score: number;
};

/** The model's query as the tool part carries it (the model sent it, so it is already in the thread). */
export const queryOf = (station: ToolStation | undefined) => str(station?.input.query);

/** The chunks a `kb_search` selected, from the part's output (D5); undefined when the output is not a search. */
export function chunksOf(
  station: ToolStation | undefined,
): { chunks: Chunk[]; insufficient: boolean } | undefined {
  const output = station?.output;
  if (!isRecord(output) || !Array.isArray(output.results)) return undefined;
  const chunks = output.results.filter(isRecord).map((r, index): Chunk => ({
    key: str(r.chunkId) ?? String(index),
    fileName: str(r.fileName) ?? "",
    section: Array.isArray(r.section) ? r.section.filter((s) => typeof s === "string") : [],
    page: num(r.pageStart) ?? null,
    score: num(r.score) ?? 0,
  }));
  return { chunks, insufficient: output.insufficientEvidence === true };
}

/** The catalog message for a step or run error code; an unknown code shows as itself. */
export function errorMessageOf(code: string, locale: Locale): string {
  return isErrorCode(code) ? errorDefinitions[code].message[locale] : code;
}

const isErrorCode = (code: string): code is ErrorCode => code in errorDefinitions;
