/**
 * SYNTHETIC run for the fake core's Inspector: the same shape and timings as a real KB run seen in the M4.2-2 check
 * (router, model, two KB tools, model, citation check, one MCP tool, title). Nothing here is customer content.
 */
import type { InspectedStep } from "../../lib/core/types.ts";

export const RUN_START = "2026-10-25T09:00:16.778Z";
export const RUN_DURATION_MS = 13_300;
export const CHAT_MODEL = "anthropic/claude-haiku-5.5";
export const KB_TOOLS_OFFERED = ["kb_search", "kb_read_section", "kb_outline", "kb_list_documents"];
export const SEARCH_TRACE_ID = "91391fd1931d4e87d63f5aaa0e2c52f7";
export const READ_TRACE_ID = "90a951c4b2e84f5c8d6a7e3f1c0b9a28";
export const REWRITE_TRACE_ID = "d445277a1f3c4b6e9a8d7c2e5b4f3a19";

type Template = Omit<InspectedStep, "step" | "startedAt" | "traceUrl"> & { at: number; toolSuffix?: string };

const base = (over: Partial<Template> & Pick<Template, "kind" | "at" | "durationMs">): Template => ({
  name: "",
  outcome: "success",
  errorCode: "",
  inputTokens: 0,
  outputTokens: 0,
  detail: {},
  costUsd: null,
  costSource: "",
  calls: 0,
  attempts: 0,
  ...over,
});

const priced = (costUsd: number) => ({ costUsd, costSource: "provider" as const, calls: 1, attempts: 1 });

/** The standard run; `toolSuffix` ties a tool step to the tool part `${runId}-${suffix}` the scripted chat streams. */
export const STANDARD_STEPS: Template[] = [
  base({
    kind: "router",
    name: "kb",
    at: 0,
    durationMs: 1225,
    inputTokens: 458,
    outputTokens: 49,
    detail: { route: "kb", confidence: 0.97, calibrated: true },
    ...priced(0.000019),
  }),
  base({
    kind: "model",
    name: CHAT_MODEL,
    at: 1225,
    durationMs: 2856,
    inputTokens: 1446,
    outputTokens: 64,
    detail: { promptRunes: { system: 645, history: 62, summary: 0 }, toolsOffered: KB_TOOLS_OFFERED },
    ...priced(0.000177),
  }),
  base({ kind: "tool", name: "kb_search", at: 4085, durationMs: 3620, toolSuffix: "kb1" }),
  base({ kind: "tool", name: "kb_read_section", at: 7705, durationMs: 240, toolSuffix: "kb2" }),
  base({
    kind: "model",
    name: CHAT_MODEL,
    at: 7990,
    durationMs: 2488,
    inputTokens: 5368,
    outputTokens: 185,
    detail: { promptRunes: { system: 645, history: 6136, summary: 0 }, toolsOffered: KB_TOOLS_OFFERED },
    ...priced(0.000698),
  }),
  base({
    kind: "citation_check",
    at: 10_520,
    durationMs: 566,
    inputTokens: 567,
    outputTokens: 40,
    detail: { pairs: 2, flagged: 1 },
    ...priced(0.000024),
  }),
  base({ kind: "tool", name: "linear_create_issue", at: 11_120, durationMs: 900, toolSuffix: "linear" }),
  base({
    kind: "title",
    at: 12_100,
    durationMs: 1065,
    inputTokens: 75,
    outputTokens: 11,
    ...priced(0.000012),
  }),
];

/** Tool steps that ragx served carry its trace id; other tools never do. */
export const TRACE_OF_SUFFIX: Record<string, string> = { kb1: SEARCH_TRACE_ID, kb2: READ_TRACE_ID };

/** The extra step of a run whose first search found nothing: chat.fast rewrote the query and the search ran again. */
export const REWRITE_STEP: Template = base({
  kind: "rewrite",
  name: "kb_search",
  at: 7705,
  durationMs: 820,
  inputTokens: 64,
  outputTokens: 18,
  toolSuffix: "kb1",
  ...priced(0.000031),
});

/** A run from before M4: steps only, with no detail, no ledger rows and no link. */
export const LEGACY_STEPS: Template[] = [
  base({ kind: "router", name: "kb", at: 0, durationMs: 1100 }),
  base({ kind: "tool", name: "kb_search", at: 2300, durationMs: 3300 }),
  base({ kind: "model", name: CHAT_MODEL, at: 5700, durationMs: 2600 }),
];

export type { Template };
