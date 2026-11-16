import { describe, expect, it } from "vitest";

import type { ChatMessage, ChatPart } from "./contract";
import {
  citationNumber,
  citedNumbers,
  groupSources,
  type Citation,
  isNarration,
  isThinking,
  runLines,
  settledSegments,
  splitTurn,
  toolCount,
  toRunView,
  toToolStation,
} from "./run-view";

const locator = {
  fileId: "d1",
  kbId: "k1",
  fileName: "a.pdf",
  kbName: "KB",
  section: [],
  pageStart: 3,
  pageEnd: 3,
  blockIds: ["b1"],
  score: 0.9,
  locators: [],
};

const message: ChatMessage = {
  id: "a1",
  role: "assistant",
  metadata: { runId: "R-1" },
  parts: [
    {
      type: "reasoning",
      id: "r1",
      text: "Plan",
      state: "done",
      providerMetadata: { thomas: { durationMs: 1200 } },
    },
    {
      type: "dynamic-tool",
      toolName: "kb_search",
      toolCallId: "k1",
      state: "output-available",
      input: { query: "q" },
      output: { results: [], insufficientEvidence: false },
      toolMetadata: { line: "kb", source: "Chính sách", durationMs: 600 },
    },
    {
      type: "source-document",
      sourceId: "S1",
      mediaType: "application/pdf",
      title: "§2.1",
      filename: "a.pdf",
      providerMetadata: { thomas: locator },
    },
    { type: "text", text: "Answer [1]", state: "done" },
    {
      type: "dynamic-tool",
      toolName: "linear_create_issue",
      toolCallId: "l1",
      state: "approval-requested",
      input: { team: "CS" },
      approval: { id: "ap1" },
      toolMetadata: { line: "mcp", source: "Linear" },
    },
  ],
};

describe("toRunView", () => {
  it("groups stations around the answer text", () => {
    const view = toRunView(message);
    expect(view.segments.map((s) => s.kind)).toEqual(["steps", "text", "steps"]);
    expect(view.runId).toBe("R-1");
  });

  it("carries line, source, timing and approval from the protocol metadata", () => {
    const view = toRunView(message);
    const [first] = view.segments;
    expect(first?.kind === "steps" && first.stations[0]).toMatchObject({
      kind: "reasoning",
      durationMs: 1200,
      live: false,
    });
    expect(view.stations[1]).toMatchObject({
      kind: "tool",
      line: "kb",
      source: "Chính sách",
      state: "done",
      durationMs: 600,
    });
    expect(view.stations[2]).toMatchObject({
      kind: "tool",
      line: "mcp",
      state: "awaiting",
      approvalId: "ap1",
    });
  });

  it("numbers a citation from its sourceId with its locator", () => {
    const view = toRunView(message);
    expect(view.citations).toEqual([{ n: 1, sourceId: "S1", title: "§2.1", fileName: "a.pdf", locator }]);
  });

  it("summarises tool count and the lines touched", () => {
    const view = toRunView(message);
    expect(toolCount(view.stations)).toBe(2);
    expect(runLines(view.stations)).toEqual(["model", "kb", "mcp"]);
  });

  it("never trusts an unknown line from tool metadata", () => {
    const view = toRunView({
      ...message,
      parts: [
        {
          type: "dynamic-tool",
          toolName: "x",
          toolCallId: "x1",
          state: "input-available",
          input: {},
          toolMetadata: { line: "rainbow" },
        },
      ],
    });
    expect(view.stations[0]).toMatchObject({ line: "app", source: "x", state: "running" });
  });
});

const locatorWire = {
  fileId: "f1",
  kbId: "k1",
  fileName: "a.pdf",
  kbName: "KB",
  section: [],
  pageStart: 1,
  pageEnd: 1,
  blockIds: ["b1"],
  score: 0.9,
  locators: [],
};

function source(sourceId: string) {
  return {
    type: "source-document" as const,
    sourceId,
    mediaType: "application/pdf",
    title: sourceId,
    filename: "a.pdf",
    providerMetadata: { thomas: locatorWire },
  };
}

describe("citations, flags, compaction and steer", () => {
  it("numbers citations from sourceId, not order", () => {
    const view = toRunView({
      id: "a2",
      role: "assistant",
      parts: [
        source("S4"),
        source("S1"),
        source("bogus"),
        { type: "text", text: "x [4] y [1]", state: "done" },
      ],
    } as ChatMessage);
    expect(view.citations.map((c) => c.n)).toEqual([4, 1]);
    expect(citationNumber("S12")).toBe(12);
    expect(citationNumber("12")).toBeUndefined();
  });

  it("collects citation flags by source number", () => {
    const view = toRunView({
      id: "a3",
      role: "assistant",
      parts: [
        source("S2"),
        {
          type: "data-citations",
          id: "f",
          data: { flags: [{ sourceId: "S2", claim: "Giá 500k", probability: 0.12 }] },
        },
      ],
    } as ChatMessage);
    expect(view.flags.get(2)).toEqual([{ sourceId: "S2", claim: "Giá 500k", probability: 0.12 }]);
  });

  it("keeps the original answer text and exposes the regenerated answer beside it", () => {
    const view = toRunView({
      id: "a3r",
      role: "assistant",
      parts: [
        { type: "text", text: "Giá 500k [1].", state: "done" },
        {
          type: "data-citation-regenerated",
          id: "r",
          data: { ofMessageId: "a3r", text: "Giá 400k [1].", flagsBefore: 1, flagsAfter: 0 },
        },
      ],
    } as ChatMessage);
    expect(view.segments).toEqual([{ kind: "text", id: "t0", text: "Giá 500k [1].", streaming: false }]);
    expect(view.regenerated).toEqual({
      ofMessageId: "a3r",
      text: "Giá 400k [1].",
      flagsBefore: 1,
      flagsAfter: 0,
    });
  });

  it("has no regenerated answer unless core sent one", () => {
    expect(toRunView({ id: "a3n", role: "assistant", parts: [] } as ChatMessage).regenerated).toBeUndefined();
  });

  it("keeps the compaction notice, the context window and steer stations", () => {
    const view = toRunView({
      id: "a4",
      role: "assistant",
      metadata: { runId: "r1" },
      parts: [
        { type: "data-compaction", id: "c", data: { summarizedTurns: 6 } },
        { type: "data-steer", id: "s", data: { text: "Chỉ cần bảng giá" } },
        {
          type: "data-usage",
          id: "u",
          data: {
            runId: "r1",
            inputTokens: 900,
            outputTokens: 100,
            costUsd: null,
            ttftMs: 1,
            durationMs: 2,
            contextWindow: 10_000,
          },
        },
      ],
    } as ChatMessage);
    expect(view.compaction).toEqual({ summarizedTurns: 6 });
    expect(view.contextWindow).toBe(10_000);
    expect(view.stations).toContainEqual({ kind: "steer", id: "s", text: "Chỉ cần bảng giá" });
  });
});

describe("settledSegments", () => {
  it.each([false, true])("retains warnings by key after settle (stored reload: %s)", (reload) => {
    const parts: ChatPart[] = [
      { type: "text", text: "Answer" },
      { type: "data-status", data: { key: "mcp_unavailable", label: "Máy chủ Notes MCP không khả dụng." } },
      { type: "data-status", data: { key: "checking_citations", label: "Checking citations…" } },
      { type: "data-status", data: { key: "composio_unavailable", label: "Composio Notes is unavailable." } },
      // A label that happens to match a key is still only display text.
      { type: "data-status", data: { key: "thinking", label: "mcp_unavailable" } },
    ];
    const message: ChatMessage = { id: "warning", role: "assistant", parts };
    const view = toRunView(reload ? JSON.parse(JSON.stringify(message)) : message, {
      lastRunStatus: "completed",
    });
    expect(settledSegments(view.segments, true)).toBe(view.segments);
    const settled = settledSegments(view.segments, false);
    expect(settled).toHaveLength(2);
    expect(settled[1]).toMatchObject({
      kind: "steps",
      stations: [
        { key: "mcp_unavailable", label: "Máy chủ Notes MCP không khả dụng." },
        { key: "composio_unavailable", label: "Composio Notes is unavailable." },
      ],
    });
  });

  const view = toRunView({
    id: "a2",
    role: "assistant",
    parts: [
      { type: "data-status", data: { label: "Đang tìm trong KB…" } },
      { type: "text", text: "Đáp [1].", state: "done" },
      { type: "data-status", data: { label: "Đang kiểm tra trích dẫn…" } },
    ],
  });

  it("drops a progress label that trails the answer once the run is over", () => {
    expect(view.segments.map((s) => s.kind)).toEqual(["steps", "text", "steps"]);
    expect(settledSegments(view.segments, false).map((s) => s.kind)).toEqual(["steps", "text"]);
  });

  it("keeps it while the run is still streaming", () => {
    expect(settledSegments(view.segments, true)).toBe(view.segments);
  });

  it("keeps a trailing tool station: it is a result, not a progress label", () => {
    const withTool = toRunView({
      id: "a3",
      role: "assistant",
      parts: [
        { type: "text", text: "Đáp.", state: "done" },
        {
          type: "dynamic-tool",
          toolName: "kb_search",
          toolCallId: "c1",
          state: "output-available",
          input: {},
          output: {},
        },
      ],
    });
    expect(settledSegments(withTool.segments, false)).toBe(withTool.segments);
  });
});

describe("isThinking", () => {
  const tool = (state: "input-available" | "output-available" | "output-error" | "output-denied") =>
    ({
      type: "dynamic-tool",
      toolName: "kb_search",
      toolCallId: "t1",
      state,
      input: {},
      ...(state === "output-available" ? { output: {} } : {}),
      ...(state === "output-error" ? { errorText: "TOOL_FAILED" } : {}),
    }) as ChatMessage["parts"][number];
  const thinking = (parts: ChatMessage["parts"], streaming = true) =>
    isThinking(toRunView({ id: "a", role: "assistant", parts }).segments, streaming);

  it("shows right after send, before the first part arrives", () => {
    expect(thinking([])).toBe(true);
  });

  it("shows after a finished tool station, whether it returned or failed, and after a denied one", () => {
    expect(thinking([tool("output-available")])).toBe(true);
    expect(thinking([tool("output-error")])).toBe(true);
    expect(thinking([tool("output-denied")])).toBe(true);
  });

  it("shows after a steer note and after a finished reasoning part", () => {
    expect(thinking([{ type: "data-steer", id: "s", data: { text: "x" } }])).toBe(true);
    expect(thinking([{ type: "reasoning", id: "r", text: "Plan", state: "done" }])).toBe(true);
  });

  it("looks past parts that draw nothing on the line", () => {
    expect(
      thinking([
        tool("output-available"),
        { type: "source-document", sourceId: "S1", mediaType: "application/pdf", title: "§1" },
        { type: "data-compaction", id: "c", data: { summarizedTurns: 2 } },
      ]),
    ).toBe(true);
  });

  it("stays quiet while reasoning streams, a tool runs or text streams", () => {
    expect(thinking([{ type: "reasoning", id: "r", text: "Pl", state: "streaming" }])).toBe(false);
    expect(thinking([tool("input-available")])).toBe(false);
    expect(thinking([{ type: "text", text: "Đáp", state: "streaming" }])).toBe(false);
  });

  it("stays quiet after the answer text ended: the writing note already says the run is working", () => {
    expect(thinking([{ type: "text", text: "Đáp.", state: "done" }])).toBe(false);
  });

  it("shows while a trailing progress station is active, until the next output arrives", () => {
    expect(thinking([{ type: "data-status", id: "p", data: { label: "Đang kiểm tra trích dẫn…" } }])).toBe(
      true,
    );
  });

  it("never shows once the message is settled, whatever its last part is", () => {
    expect(thinking([], false)).toBe(false);
    expect(thinking([tool("output-available")], false)).toBe(false);
    expect(thinking([{ type: "reasoning", id: "r", text: "Plan", state: "done" }], false)).toBe(false);
  });
});

type DynamicToolPart = Extract<ChatPart, { type: "dynamic-tool" }>;

/** A stored `dynamic-tool` part as core writes it; the defaults are an App tool waiting on its sign. */
function dynamicTool(over: Record<string, unknown>): DynamicToolPart {
  return {
    type: "dynamic-tool",
    toolName: "app_sample_create_note",
    toolCallId: "call_1",
    state: "approval-requested",
    input: { title: "Họp" },
    approval: { id: "appr_1" },
    toolMetadata: { line: "app", source: "Sample App" },
    ...over,
  } as DynamicToolPart;
}

describe("toToolStation: closed approvals", () => {
  it("maps output-denied with a reason to a closed station", () => {
    const station = toToolStation(
      dynamicTool({ state: "output-denied", approval: { id: "appr_1", approved: false, reason: "expired" } }),
    );
    expect(station).toMatchObject({ state: "denied", closedReason: "expired" });
  });

  it.each(["stopped", "superseded"] as const)("keeps the %s reason core wrote", (reason) => {
    const part = dynamicTool({ state: "output-denied", approval: { id: "appr_1", approved: false, reason } });
    expect(toToolStation(part).closedReason).toBe(reason);
  });

  it("an owner deny without a reason is closedReason denied", () => {
    const station = toToolStation(
      dynamicTool({ state: "output-denied", approval: { id: "appr_1", approved: false } }),
    );
    expect(station.closedReason).toBe("denied");
  });

  it("an unknown reason is the owner's deny, never a made-up label", () => {
    const station = toToolStation(
      dynamicTool({ state: "output-denied", approval: { id: "appr_1", approved: false, reason: "weird" } }),
    );
    expect(station.closedReason).toBe("denied");
  });

  it("App tools use the app line and the app's name as source", () => {
    const station = toToolStation(
      dynamicTool({
        toolName: "app_sample_echo_time",
        toolMetadata: { line: "app", source: "Sample App" },
      }),
    );
    expect(station).toMatchObject({ line: "app", source: "Sample App" });
  });

  it("a pending or answered-and-running tool has no closed reason", () => {
    expect(toToolStation(dynamicTool({})).closedReason).toBeUndefined();
    expect(
      toToolStation(dynamicTool({ state: "output-available", output: {} })).closedReason,
    ).toBeUndefined();
  });
});

describe("toToolStation: an answered approval whose continuation ended", () => {
  const answered = () =>
    dynamicTool({ state: "approval-responded", approval: { id: "appr_1", approved: true } });

  it.each(["failed", "cancelled", "completed"] as const)(
    "is an interrupted station without buttons when the last run is %s",
    (lastRunStatus) => {
      expect(toToolStation(answered(), { lastRunStatus })).toMatchObject({
        state: "error",
        closedReason: "interrupted",
        approvalId: undefined,
      });
    },
  );

  it("a reload during a live continuation is not interrupted", () => {
    const station = toToolStation(answered(), { lastRunStatus: "running" });
    expect(station.closedReason).toBeUndefined();
    expect(station.state).toBe("running");
  });

  it("is not interrupted while this tab has no settled run to judge by", () => {
    expect(toToolStation(answered()).closedReason).toBeUndefined();
    expect(toToolStation(answered(), { lastRunStatus: "awaiting_approval" }).closedReason).toBeUndefined();
  });

  it("toRunView applies the last run's status to its stations", () => {
    const view = toRunView({ id: "a1", role: "assistant", parts: [answered()] }, { lastRunStatus: "failed" });
    expect(view.stations[0]).toMatchObject({ kind: "tool", closedReason: "interrupted" });
  });
});

/**
 * Core numbers a run's reasoning parts `r1`, `r2`, ... from one counter per run, and an approval continuation appends
 * to the parked turn's message, so the merged parts carry the same explicit id twice (3a.fu-5 D1).
 */
describe("ids across a parked turn and its continuation", () => {
  const reasoning = (id: string, text: string, state: "done" | "streaming" = "done"): ChatPart => ({
    type: "reasoning",
    id,
    text,
    state,
  });
  const parked: ChatMessage = {
    id: "a1",
    role: "assistant",
    parts: [
      reasoning("r1", "before the sign"),
      {
        type: "dynamic-tool",
        toolName: "create_note",
        toolCallId: "call_1",
        state: "output-available",
        input: {},
        output: {},
        approval: { id: "appr_1", approved: true },
        toolMetadata: { line: "app", source: "Sample" },
      },
      reasoning("r1", "after the sign"),
      { type: "text", text: "Done", state: "done" },
    ],
  };

  it("gives every station and segment of the merged message its own id", () => {
    const view = toRunView(parked);
    const stationIds = view.stations.map((s) => s.id);
    expect(new Set(stationIds).size).toBe(stationIds.length);
    const segmentIds = view.segments.map((s) => s.id);
    expect(new Set(segmentIds).size).toBe(segmentIds.length);
    expect(view.segments.flatMap((s) => (s.kind === "steps" ? s.stations : [])).map((s) => s.id)).toEqual(
      stationIds,
    );
  });

  it("keeps the first id as it came and stays the same on every rebuild", () => {
    const first = toRunView(parked).stations.map((s) => s.id);
    expect(first[0]).toBe("r1");
    expect(toRunView(structuredClone(parked)).stations.map((s) => s.id)).toEqual(first);
  });

  it("is also unique while the continuation is still streaming", () => {
    const streaming: ChatMessage = {
      ...parked,
      parts: [...parked.parts.slice(0, 2), reasoning("r1", "thinking", "streaming")],
    };
    const ids = toRunView(streaming).stations.map((s) => s.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

describe("citedNumbers / groupSources", () => {
  const cite = (n: number, fileId: string, section: string): Citation => ({
    n,
    sourceId: `S${n}`,
    title: section,
    fileName: `${fileId}.pdf`,
    locator: { fileId, section: [section], score: 0.5 } as unknown as Citation["locator"],
  });
  const all = [cite(1, "a", "x"), cite(2, "b", "y"), cite(3, "a", "z"), cite(4, "a", "z"), cite(5, "c", "w")];

  it("lists numbers by first occurrence, only known ones, block markers counting for their source", () => {
    const known = new Set([1, 2, 3]);
    expect(citedNumbers(["B[3.2] A[1][3] C[9] [S1-a.md]", "D[2]"], known)).toEqual([3, 1, 2]);
  });

  it("groups cited sources by file in citation order and dedupes the rest behind other", () => {
    const grouped = groupSources(all, [3, 2]);
    expect(grouped.cited.map((g) => [g.fileName, g.items.map((c) => c.n)])).toEqual([
      ["a.pdf", [3]],
      ["b.pdf", [2]],
    ]);
    // S4 repeats cited S3's file+section; S1 and S5 stay.
    expect(grouped.other.flatMap((g) => g.items.map((c) => c.n))).toEqual([1, 5]);
    expect(grouped.otherCount).toBe(2);
  });

  it("puts everything in other when nothing is cited", () => {
    const grouped = groupSources(all, []);
    expect(grouped.cited).toEqual([]);
    expect(grouped.otherCount).toBe(4);
  });
});

describe("isNarration", () => {
  const known = new Set([1, 2]);

  it("takes short plain interim talk, inline Markdown included", () => {
    expect(isNarration("Let me look closer.", known)).toBe(true);
    expect(isNarration("**Nothing direct** about `jev-1.14`; searching again.", known)).toBe(true);
  });

  it("keeps text that cites a known source, and ignores brackets that cite nothing", () => {
    expect(isNarration("Refund takes 30 days [2].", known)).toBe(false);
    expect(isNarration("See section [1.2] first.", known)).toBe(false);
    expect(isNarration("The array a[9] is not a citation.", known)).toBe(true);
  });

  it.each([
    ["a table", "| Plan | Days |\n| --- | --- |\n| Pro | 30 |"],
    ["a table without outer pipes", "Plan | Days\n--- | ---\nPro | 30"],
    ["a list", "Next:\n- read the policy\n- compare"],
    ["a numbered list", "Steps:\n1. read\n2. compare"],
    ["a heading", "## Findings\nNone."],
    ["a code fence", "Try:\n```sh\nls\n```"],
  ])("keeps %s as answer content", (_name, text) => {
    expect(isNarration(text, known)).toBe(false);
  });
});

describe("splitTurn", () => {
  const known = new Set([2]);
  const tool = (id: string): ChatPart => ({
    type: "dynamic-tool",
    toolName: "kb_search",
    toolCallId: id,
    state: "output-available",
    input: {},
    output: {},
  });
  const text = (value: string, state: "done" | "streaming" = "done"): ChatPart => ({
    type: "text",
    text: value,
    state,
  });
  const segmentsOf = (parts: ChatPart[]) => toRunView({ id: "m", role: "assistant", parts }).segments;
  const textsOf = (answer: { text: string }[]) => answer.map((s) => s.text);

  it("puts every station and the interim talk in the work and only the other text in the answer", () => {
    const { work, answer } = splitTurn(
      segmentsOf([
        { type: "reasoning", id: "r1", text: "a", state: "done" },
        tool("k1"),
        text("interim"),
        tool("k2"),
        { type: "reasoning", id: "r2", text: "b", state: "done" },
        tool("k3"),
        text("final"),
      ]),
      known,
    );
    expect(work.map((s) => s.kind)).toEqual(["reasoning", "tool", "narration", "tool", "reasoning", "tool"]);
    expect(work[2]).toMatchObject({ kind: "narration", text: "interim" });
    expect(textsOf(answer)).toEqual(["final"]);
  });

  it("keeps a cited table before a later tool in the answer, in order, with the later stations in the work", () => {
    const table = "| Plan | Days |\n| --- | --- |\n| Pro | 30 [2] |";
    const { work, answer } = splitTurn(
      segmentsOf([
        { type: "reasoning", id: "r1", text: "a", state: "done" },
        tool("k1"),
        text(table),
        tool("k2"),
        text("Ticket filed."),
      ]),
      known,
    );
    expect(work.map((s) => s.kind)).toEqual(["reasoning", "tool", "tool"]);
    expect(textsOf(answer)).toEqual([table, "Ticket filed."]);
  });

  it("gives the same split for a reloaded message as for the one that streamed", () => {
    const streamed = splitTurn(
      segmentsOf([tool("k1"), text("interim"), tool("k2"), text("final", "streaming")]),
      known,
    );
    const reloaded = splitTurn(segmentsOf([tool("k1"), text("interim"), tool("k2"), text("final")]), known);
    expect(streamed.work).toEqual(reloaded.work);
    expect(textsOf(streamed.answer)).toEqual(textsOf(reloaded.answer));
  });

  it("leaves a message without a tool round as an answer", () => {
    const { work, answer } = splitTurn(segmentsOf([text("only")]), known);
    expect(work).toEqual([]);
    expect(answer).toHaveLength(1);
  });

  it("keeps text that precedes a parked tool inside the work, with no answer", () => {
    const { work, answer } = splitTurn(segmentsOf([text("let me check"), tool("k1")]), known);
    expect(work.map((s) => s.kind)).toEqual(["narration", "tool"]);
    expect(answer).toEqual([]);
  });
});
