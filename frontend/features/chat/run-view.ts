/**
 * The only place that knows the AI SDK message protocol. It turns a streamed `ChatMessage` into the
 * Metro view model the presentational components draw: stations on a line, answer text, citations, usage.
 */
import { toolLineOf, type ToolLine } from "@/components/lines";
import type { RunSummary } from "@/lib/core/types";
import { isSourceUnavailable } from "./status";
import { citationBlocks } from "./citation-passages";

import {
  APPROVAL_REASON,
  METADATA_NS,
  SETTLED_RUN_STATUSES,
  SOURCE_ID_PATTERN,
  type ChatMessage,
  type ChatPart,
  type CitationFlag,
  type CitationLocator,
  type CitationRegenerated,
  type ClosedReason,
  type RunUsage,
  type ToolMeta,
} from "./contract";

export type ToolState = "running" | "awaiting" | "done" | "error" | "denied";

export type ReasoningStation = {
  kind: "reasoning";
  id: string;
  text: string;
  live: boolean;
  durationMs?: number;
};
export type StatusStation = { kind: "status"; id: string; label: string; key?: string };
export type ToolStation = {
  kind: "tool";
  id: string;
  name: string;
  /** Human title the runtime gives the tool (MCP annotations, App manifest); falls back to `name`. */
  title: string;
  line: ToolLine;
  source: string;
  state: ToolState;
  input: Record<string, unknown>;
  output?: unknown;
  errorText?: string;
  durationMs?: number;
  approvalId?: string;
  /** Set once the sign no longer takes an answer: the owner's deny, core closing it, or a continuation that died. */
  closedReason?: ClosedReason;
  /** True when the owner explicitly allowed this call at its approval sign. */
  ownerApproved: boolean;
};
/** R17: an instruction the operator sent while the run streamed; a note on the line, not a station of any line. */
export type SteerStation = { kind: "steer"; id: string; text: string };
export type Station = ReasoningStation | StatusStation | ToolStation | SteerStation;

export type Segment = { kind: "steps"; id: string; stations: Station[] } | TextSegment;
type TextSegment = { kind: "text"; id: string; text: string; streaming: boolean };

/**
 * Text the model wrote between tool rounds. It is part of the work, not of the answer: it sits in the one trail,
 * in order, and is not a station of any line (no tool ran, nothing was thought), so it is not in `RunView.stations`.
 */
export type NarrationStep = { kind: "narration"; id: string; text: string };
/** One row of the work trail: a station or the model's narration between rounds. */
export type WorkStep = Station | NarrationStep;

export type Citation = {
  n: number;
  sourceId: string;
  title: string;
  fileName: string;
  locator: CitationLocator | undefined;
  blocks?: { blockId: string; text: string }[];
};

export type RunView = {
  segments: Segment[];
  citations: Citation[];
  /** Citation numbers the answer text (and its regenerated version) points at, in order of first appearance. */
  cited: number[];
  /** O4 flags by citation number; a number with flags draws a warning ring on its roundels. */
  flags: Map<number, CitationFlag[]>;
  /** O1: older turns were summarized before this run. */
  compaction: { summarizedTurns: number } | undefined;
  /** M6 measure 4: the answer written again after flags. It follows the original text, which is never replaced. */
  regenerated: CitationRegenerated | undefined;
  usage: RunUsage | undefined;
  /** R18: the effective window core measured this run against (Q2); undefined on older messages. */
  contextWindow: number | undefined;
  runId: string | undefined;
  /** Every tool call in the run, for the summary row and the inspector. */
  stations: Station[];
};

type DynamicToolPart = Extract<ChatPart, { type: "dynamic-tool" }>;

const toolStates: Record<DynamicToolPart["state"], ToolState> = {
  "input-streaming": "running",
  "input-available": "running",
  "approval-requested": "awaiting",
  "approval-responded": "running",
  "output-available": "done",
  "output-error": "error",
  "output-denied": "denied",
};

function thomasMeta<T>(metadata: unknown): T | undefined {
  return (metadata as Record<string, T> | undefined)?.[METADATA_NS];
}

function toolMeta(part: DynamicToolPart): ToolMeta {
  // Metadata arrives over the wire; an unknown line falls back to Apps rather than inventing a colour.
  const meta = part.toolMetadata as { line?: unknown; source?: string; durationMs?: number } | undefined;
  const line = toolLineOf(meta?.line) ?? "app";
  return { line, source: meta?.source ?? part.toolName, durationMs: meta?.durationMs };
}

/** What the view needs from outside the message: how the thread's latest run ended, when this tab knows. */
export type RunViewContext = {
  lastRunStatus?: RunSummary["status"];
  /** Another turn follows this message, so its continuation can no longer be active. */
  historical?: boolean;
};

const closedByCore = new Set<string>([
  APPROVAL_REASON.expired,
  APPROVAL_REASON.stopped,
  APPROVAL_REASON.superseded,
]);
const isSettled = (status: RunSummary["status"] | undefined) =>
  status !== undefined && (SETTLED_RUN_STATUSES as readonly string[]).includes(status);

/**
 * Why a denied part is closed: core writes `expired`, `stopped` or `superseded` when it closes the approval itself;
 * anything else is the owner's own "no". An answered approval (`approval-responded`) whose run already ended has no
 * continuation coming (core writes that state at consume time), so a reload would otherwise show it running forever.
 * It is keyed on the run's status, not on "not streaming": a reload during a live continuation keeps its normal look.
 */
function closedReasonOf(part: DynamicToolPart, context: RunViewContext): ClosedReason | undefined {
  if (part.state === "output-denied") {
    const reason = part.approval?.reason;
    return reason !== undefined && closedByCore.has(reason) ? (reason as ClosedReason) : "denied";
  }
  if (part.state === "approval-responded" && (context.historical || isSettled(context.lastRunStatus)))
    return "interrupted";
  return undefined;
}

export function toToolStation(part: DynamicToolPart, context: RunViewContext = {}): ToolStation {
  const meta = toolMeta(part);
  const closedReason = closedReasonOf(part, context);
  return {
    kind: "tool",
    id: part.toolCallId,
    name: part.toolName,
    title: part.title ?? part.toolName,
    line: meta.line,
    source: meta.source,
    state: closedReason === "interrupted" ? "error" : toolStates[part.state],
    closedReason,
    input: (part.input ?? {}) as Record<string, unknown>,
    output: part.state === "output-available" ? part.output : undefined,
    errorText: part.state === "output-error" ? part.errorText : undefined,
    ownerApproved: part.approval?.approved === true,
    durationMs: meta.durationMs,
    approvalId: part.state === "approval-requested" ? part.approval.id : undefined,
  };
}

function toStation(part: ChatPart, index: number, context: RunViewContext): Station | undefined {
  if (part.type === "reasoning") {
    const duration = thomasMeta<{ durationMs: number }>(part.providerMetadata)?.durationMs;
    return {
      kind: "reasoning",
      id: part.id ?? `r${index}`,
      text: part.text,
      live: part.state === "streaming",
      durationMs: duration,
    };
  }
  if (part.type === "dynamic-tool") return toToolStation(part, context);
  if (part.type === "data-status")
    return { kind: "status", id: part.id ?? `s${index}`, label: part.data.label, key: part.data.key };
  if (part.type === "data-steer") return { kind: "steer", id: part.id ?? `st${index}`, text: part.data.text };
  return undefined;
}

/** `S{n}` → n (ruling C2-4); anything else is not a citation the answer can point at. */
export function citationNumber(sourceId: string): number | undefined {
  const match = SOURCE_ID_PATTERN.exec(sourceId);
  return match?.[1] ? Number(match[1]) : undefined;
}

function toCitation(part: Extract<ChatPart, { type: "source-document" }>): Citation | undefined {
  const n = citationNumber(part.sourceId);
  if (n === undefined) return undefined;
  return {
    n,
    sourceId: part.sourceId,
    title: part.title,
    fileName: part.filename ?? part.title,
    locator: thomasMeta<CitationLocator>(part.providerMetadata),
  };
}

function pushStation(segments: Segment[], station: Station) {
  const last = segments.at(-1);
  if (last?.kind === "steps") last.stations.push(station);
  else segments.push({ kind: "steps", id: `steps-${station.id}`, stations: [station] });
}

/** Adds a flagged `S{n}` to its citation number; a flag on an unknown id points at nothing the answer can cite. */
function addFlags(view: RunView, flags: CitationFlag[]) {
  for (const flag of flags) {
    const n = citationNumber(flag.sourceId);
    if (n !== undefined) view.flags.set(n, [...(view.flags.get(n) ?? []), flag]);
  }
}

function addCitation(view: RunView, part: Extract<ChatPart, { type: "source-document" }>) {
  const citation = toCitation(part);
  if (citation && !view.citations.some((c) => c.n === citation.n)) view.citations.push(citation);
}

function addUsage(view: RunView, usage: RunUsage) {
  view.usage = usage;
  const window = (usage as { contextWindow?: unknown }).contextWindow;
  view.contextWindow = typeof window === "number" && window > 0 ? window : undefined;
}

function addText(view: RunView, part: Extract<ChatPart, { type: "text" }>, index: number) {
  if (part.text.length === 0) return;
  view.segments.push({
    kind: "text",
    id: `t${index}`,
    text: part.text,
    streaming: part.state === "streaming",
  });
}

/** The parts that are not stations of the run line: the answer, its sources and the run's measurements. */
function addPart(view: RunView, part: ChatPart, index: number): boolean {
  switch (part.type) {
    case "text":
      addText(view, part, index);
      return true;
    case "source-document":
      addCitation(view, part);
      return true;
    case "data-usage":
      addUsage(view, part.data);
      return true;
    case "data-compaction":
      view.compaction = part.data;
      return true;
    case "data-citations":
      addFlags(view, part.data.flags);
      return true;
    case "data-citation-regenerated":
      view.regenerated = part.data;
      return true;
    default:
      return false;
  }
}

/**
 * Core numbers a run's reasoning parts `r1`, `r2`, ... from one counter per run, and an approval continuation appends
 * to the parked turn's message, so a merged message can carry the same id twice. The first keeps its id; a later one
 * gets its part index too, which is stable across renders and across a reload of the stored shape.
 */
function uniqueId(id: string, index: number, taken: Set<string>): string {
  let next = id;
  while (taken.has(next)) next = `${next}-${index}`;
  taken.add(next);
  return next;
}

export function toRunView(message: ChatMessage, context: RunViewContext = {}): RunView {
  const view: RunView = {
    segments: [],
    citations: [],
    cited: [],
    flags: new Map(),
    compaction: undefined,
    regenerated: undefined,
    usage: undefined,
    contextWindow: undefined,
    runId: message.metadata?.runId,
    stations: [],
  };
  const taken = new Set<string>();
  message.parts.forEach((part, index) => {
    if (addPart(view, part, index)) return;
    const station = toStation(part, index, context);
    if (!station) return;
    station.id = uniqueId(station.id, index, taken);
    pushStation(view.segments, station);
    view.stations.push(station);
  });
  view.citations = view.citations.map((citation) => ({
    ...citation,
    blocks: citationBlocks(message.parts, citation),
  }));
  const texts = view.segments.flatMap((s) => (s.kind === "text" ? [s.text] : []));
  if (view.regenerated) texts.push(view.regenerated.text);
  view.cited = citedNumbers(texts, new Set(view.citations.map((c) => c.n)));
  return view;
}

/**
 * A finished run drops trailing progress labels; unavailable-source warnings remain part of its evidence record.
 */
export function settledSegments(segments: Segment[], streaming: boolean): Segment[] {
  const last = segments.at(-1);
  if (streaming || last?.kind !== "steps" || !last.stations.every((s) => s.kind === "status"))
    return segments;
  const warnings = last.stations.filter((s) => s.kind === "status" && isSourceUnavailable(s.key));
  const previous = segments.slice(0, -1);
  return warnings.length ? [...previous, { ...last, stations: warnings }] : previous;
}

/** A markdown table's header rule (`| --- | :-: |`, also without outer pipes), the one line every GFM table has. */
const TABLE_RULE = /^\s*\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)+\|?\s*$/m;
/** A line that opens a block: table row, ATX heading, list item or code fence. */
const BLOCK_START = /^\s{0,3}(?:\||#{1,6}\s|[-*+]\s|\d+[.)]\s|```|~~~)/m;

/**
 * Whether a text part the model wrote before a later tool round is short interim talk ("let me look closer") rather
 * than answer content. Anything that cites a known source or lays out a block (table, list, heading, fence) is
 * content the reader must see outside the folded trail, with its citation pills and code blocks.
 */
export function isNarration(text: string, knownCitations: ReadonlySet<number>): boolean {
  if (citedNumbers([text], knownCitations).length > 0) return false;
  return !TABLE_RULE.test(text) && !BLOCK_START.test(text);
}

/**
 * One assistant turn is one work trail and its answer. The work holds every station of the turn, in order, and the
 * interim talk between tool rounds (`isNarration`); the answer is every other text part, in order, the final one
 * included. The model's text parts cut the stored stations into several segments, but the reader sees one trail,
 * live and after a reload alike.
 */
export function splitTurn(
  segments: readonly Segment[],
  knownCitations: ReadonlySet<number>,
): { work: WorkStep[]; answer: TextSegment[] } {
  const lastSteps = segments.findLastIndex((s) => s.kind === "steps");
  const work: WorkStep[] = [];
  const answer: TextSegment[] = [];
  segments.forEach((segment, index) => {
    if (segment.kind === "steps") work.push(...segment.stations);
    // Only text a later round follows can be narration; the text after the last station is the answer.
    else if (index < lastSteps && isNarration(segment.text, knownCitations))
      work.push({ kind: "narration", id: `narration-${segment.id}`, text: segment.text });
    else answer.push(segment);
  });
  return { work, answer };
}

/**
 * A busy run with nothing live to look at: the model is working on its next step. True before the first part, and
 * after a finished reasoning or tool station or a steer note; false while reasoning streams, a tool runs or text
 * streams. Two cues already say "working", so they stay as they are: a trailing progress label (core's own status,
 * drawn live) and a finished text part (the "writing the answer" note stays under it).
 */
export function isThinking(segments: Segment[], streaming: boolean): boolean {
  if (!streaming) return false;
  const last = segments.at(-1);
  if (!last) return true;
  if (last.kind === "text") return false;
  const station = last.stations.at(-1);
  return station === undefined || hasNothingLive(station);
}

function hasNothingLive(station: Station): boolean {
  switch (station.kind) {
    case "steer":
      return true;
    case "status":
      return true;
    case "reasoning":
      return !station.live;
    case "tool":
      return station.state === "done" || station.state === "error" || station.state === "denied";
  }
}

/**
 * Stations that actually ran: a tool still waiting for approval, denied, or closed before it ran (interrupted) is not
 * part of the route yet.
 */
export function travelled(stations: readonly Station[]): Station[] {
  return stations.filter(
    (s) => s.kind !== "tool" || s.state === "done" || (s.state === "error" && !s.closedReason),
  );
}

/** A run is paused, not finished, while any tool waits for the owner's answer. */
export function isAwaitingApproval(stations: readonly WorkStep[]): boolean {
  return stations.some((s) => s.kind === "tool" && s.state === "awaiting");
}

export function toolCount(stations: readonly Station[]): number {
  return stations.filter((s) => s.kind === "tool").length;
}

export function totalDurationMs(stations: readonly Station[]): number {
  return stations.reduce(
    (sum, s) => sum + (s.kind === "reasoning" || s.kind === "tool" ? (s.durationMs ?? 0) : 0),
    0,
  );
}

/** The line colours a run touched, in order, for the collapsed mini line; steer notes are not stations of a line. */
export function runLines(stations: readonly Station[]): Array<ToolLine | "model"> {
  return stations.flatMap((s) => (s.kind === "steer" ? [] : [s.kind === "tool" ? s.line : "model"]));
}

const CITE_MARKER = /\[(\d+)(?:\.\d+)?\]/g;

/**
 * The source numbers the answer actually points at, in order of first appearance. Only numbers of known sources
 * count, so a stray `[9]` or a file name in brackets cites nothing.
 */
export function citedNumbers(texts: readonly string[], known: ReadonlySet<number>): number[] {
  const seen = new Set<number>();
  for (const text of texts) {
    for (const match of text.matchAll(CITE_MARKER)) {
      const n = Number(match[1]);
      if (known.has(n)) seen.add(n);
    }
  }
  return [...seen];
}

/** One file's sources, under the file name as heading. */
export type SourceGroup = { key: string; fileName: string; items: Citation[] };

export type GroupedSources = {
  /** Sources the answer cited, grouped by file; files and rows in order of first citation. */
  cited: SourceGroup[];
  /** Retrieved but not cited, deduped by file and section, grouped by file in retrieval order. */
  other: SourceGroup[];
  otherCount: number;
};

const fileKey = (c: Citation) => c.locator?.fileId ?? c.fileName;
const sectionKey = (c: Citation) => `${fileKey(c)}|${c.locator?.section.join("›") ?? c.title}`;

function groupBy(items: readonly Citation[]): SourceGroup[] {
  const groups = new Map<string, SourceGroup>();
  for (const c of items) {
    const key = fileKey(c);
    const group = groups.get(key) ?? { key, fileName: c.fileName, items: [] };
    group.items.push(c);
    groups.set(key, group);
  }
  return [...groups.values()];
}

export function groupSources(citations: readonly Citation[], cited: readonly number[]): GroupedSources {
  const byNumber = new Map(citations.map((c) => [c.n, c]));
  const citedItems = cited.flatMap((n) => byNumber.get(n) ?? []);
  const citedSet = new Set(cited);
  const citedSections = new Set(citedItems.map(sectionKey));
  const seen = new Set<string>();
  const others = citations.filter((c) => {
    if (citedSet.has(c.n) || citedSections.has(sectionKey(c)) || seen.has(sectionKey(c))) return false;
    seen.add(sectionKey(c));
    return true;
  });
  return { cited: groupBy(citedItems), other: groupBy(others), otherCount: others.length };
}
