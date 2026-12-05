import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { describe, expect, it, vi as vitest } from "vitest";

import type { ToolStation } from "@/features/chat/run-view";
import type { InspectedStep, RunInspection } from "@/lib/core/types";
import en from "@/messages/en.json";
import vi from "@/messages/vi.json";

import { InspectorWaterfall } from "./InspectorWaterfall";
import { StepDetail } from "./StepDetail";

const T0 = Date.parse("2026-10-25T09:00:00Z");
const iso = (offsetMs: number) => new Date(T0 + offsetMs).toISOString();
const REQUEST_ID = "req_4108c411-d1aa-4469-8556-87080013b0d7";
const TRACE_URL = "http://localhost:16006/redirects/traces/91391fd1931d4e87d63f5aaa0e2c52f7";

function step(over: Partial<InspectedStep> & Pick<InspectedStep, "step" | "kind">): InspectedStep {
  return {
    name: "",
    outcome: "success",
    errorCode: "",
    inputTokens: 0,
    outputTokens: 0,
    durationMs: 1000,
    startedAt: iso(0),
    detail: {},
    costUsd: null,
    costSource: "",
    calls: 0,
    attempts: 0,
    traceUrl: "",
    ...over,
  };
}

function inspection(steps: InspectedStep[], over: Partial<RunInspection["run"]> = {}): RunInspection {
  return {
    run: {
      id: "1ecd5ca9-0691-4b56-8423-71053446c4dd",
      conversationId: "13de5925-a2f5-4631-828b-804cda59f9f2",
      assistantMessageId: "d41d982c-b170-4329-b5b6-f19ad888a8fa",
      status: "completed",
      route: "kb",
      modelRef: "anthropic/claude-haiku-5.5",
      errorCode: "",
      inputTokens: 100,
      outputTokens: 20,
      costUsd: 0.00093,
      startedAt: iso(0),
      finishedAt: iso(10_000),
      requestId: REQUEST_ID,
      ...over,
    },
    steps,
    unpricedCalls: 0,
  };
}

function tool(over: Partial<ToolStation> = {}): ToolStation {
  return {
    kind: "tool",
    id: "call-1",
    name: "kb_search",
    title: "kb_search",
    line: "kb",
    source: "Chính sách nội bộ",
    state: "done",
    input: { query: "hoàn tiền trong bao nhiêu ngày" },
    output: {
      results: [
        {
          source: 1,
          chunkId: "c1",
          fileId: "f1",
          fileName: "chinh-sach-hoan-tien-2026.pdf",
          fileVersion: 1,
          nodeId: "n1",
          section: ["Điều 2", "2.1"],
          pageStart: 3,
          pageEnd: 3,
          score: 0.82,
          blocks: [],
        },
      ],
      insufficientEvidence: false,
    },
    ownerApproved: false,
    ...over,
  };
}

function withIntl(node: ReactNode) {
  return (
    <NextIntlClientProvider locale="en" messages={en}>
      {node}
    </NextIntlClientProvider>
  );
}

function withVietnamese(node: ReactNode) {
  return (
    <NextIntlClientProvider locale="vi" messages={vi}>
      {node}
    </NextIntlClientProvider>
  );
}

describe("InspectorWaterfall", () => {
  it("draws one bar per step scaled to the run", () => {
    const steps = [
      step({ step: 1, kind: "router", name: "kb", startedAt: iso(0), durationMs: 1000 }),
      step({ step: 2, kind: "model", name: "m", startedAt: iso(1000), durationMs: 2000 }),
      step({ step: 3, kind: "tool", name: "kb_search", startedAt: iso(5000), durationMs: 4000 }),
    ];
    const { container } = render(
      withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />),
    );
    const bars = [...container.querySelectorAll<HTMLElement>('[data-slot="step-bar"]')];
    expect(bars).toHaveLength(3);
    const geometry = bars.map((bar) => ({
      left: parseFloat(bar.style.left),
      width: parseFloat(bar.style.width),
    }));
    // The run lasts 10 s: a step's width is its duration over the run, its offset is its start over the run.
    expect(geometry[0]?.left).toBeCloseTo(0);
    expect(geometry[0]?.width).toBeCloseTo(10);
    expect(geometry[1]?.left).toBeCloseTo(10);
    expect(geometry[1]?.width).toBeCloseTo(20);
    expect(geometry[2]?.left).toBeCloseTo(50);
    expect(geometry[2]?.width).toBeCloseTo(40);
  });

  it("keeps zero-duration steps at zero width and marks them accessibly", () => {
    const steps = [
      step({ step: 1, kind: "router", startedAt: iso(0), durationMs: 0 }),
      step({ step: 2, kind: "model", startedAt: iso(0), durationMs: 1000 }),
    ];
    const { container } = render(
      withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />),
    );
    const zeroRow = screen.getByRole("button", { name: /Router/ });
    const bars = [...container.querySelectorAll<HTMLElement>('[data-slot="step-bar"]')];

    expect(bars[0]?.style.width).toBe("0%");
    expect(zeroRow).toHaveAccessibleName(new RegExp(en.inspector.zeroDuration));
    expect(container.querySelector('[data-slot="step-zero-tick"]')).toBeInTheDocument();
  });

  it('cost shows "chưa rõ chi phí" for unknown and "–" for no ledger row', () => {
    const steps = [
      step({ step: 1, kind: "model", name: "unpriced-model", costSource: "unknown", calls: 1, attempts: 1 }),
      step({ step: 2, kind: "tool", name: "kb_search", startedAt: iso(2000) }),
    ];
    render(withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />));
    const unknownRow = screen.getByRole("button", { name: /unpriced-model/ });
    expect(within(unknownRow).getByText(en.common.costUnknown)).toBeInTheDocument();
    const toolRow = screen.getByRole("button", { name: /kb_search/ });
    expect(within(toolRow).getByText("–")).toBeInTheDocument();
    expect(within(toolRow).queryByText(en.common.costUnknown)).not.toBeInTheDocument();
  });

  it('a priced zero step reads as an exact cost, apart from "–" and "chưa rõ chi phí"', () => {
    const steps = [
      step({
        step: 1,
        kind: "title",
        name: "free",
        costUsd: 0,
        costSource: "price_table",
        calls: 1,
        attempts: 1,
      }),
      step({ step: 2, kind: "tool", name: "kb_search", startedAt: iso(2000) }),
    ];
    render(withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />));
    const zeroRow = screen.getByRole("button", { name: /free/ });
    expect(within(zeroRow).getByText("$0.000000")).toBeInTheDocument();
    expect(within(zeroRow).queryByText("$0.00")).not.toBeInTheDocument();
    expect(within(zeroRow).queryByText("–")).not.toBeInTheDocument();
    expect(within(zeroRow).queryByText(en.common.costUnknown)).not.toBeInTheDocument();
  });

  it("insets an opened step by the row's own padding so its numbers line up with the cost column", async () => {
    const user = userEvent.setup();
    render(
      withIntl(
        <InspectorWaterfall inspection={inspection([step({ step: 1, kind: "title" })])} stations={[]} />,
      ),
    );
    await user.click(screen.getByRole("button", { name: /Title/ }));
    const detail = document.getElementById(
      screen.getByRole("button", { name: /Title/ }).getAttribute("aria-controls") ?? "",
    );
    expect(detail).toHaveClass("pr-2");
  });

  it("request id has a copy button", async () => {
    const user = userEvent.setup();
    render(
      withIntl(
        <InspectorWaterfall inspection={inspection([step({ step: 1, kind: "title" })])} stations={[]} />,
      ),
    );
    expect(screen.getByText(REQUEST_ID)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: en.inspector.copyRequestId }));
    expect(await navigator.clipboard.readText()).toBe(REQUEST_ID);
  });

  it("renders a run from before M4: no detail, no cost, no link", async () => {
    const user = userEvent.setup();
    const legacy = inspection([step({ step: 1, kind: "tool", name: "kb_search" })], { costUsd: null });
    render(withIntl(<InspectorWaterfall inspection={legacy} stations={[]} />));
    await user.click(screen.getByRole("button", { name: /kb_search/ }));
    expect(screen.queryByRole("link", { name: en.inspector.openTrace })).not.toBeInTheDocument();
  });
});

describe("StepDetail", () => {
  it('shows router confidence as a percent and "calibrated"', () => {
    const router = step({
      step: 1,
      kind: "router",
      name: "kb",
      detail: { route: "kb", confidence: 0.97, calibrated: true },
    });
    render(withIntl(<StepDetail step={router} station={undefined} />));
    expect(screen.getByText(/97%/)).toBeInTheDocument();
    expect(screen.getByText(new RegExp(en.inspector.calibrated))).toBeInTheDocument();
  });

  it("joins a tool step to its parts by toolCallId", () => {
    const toolStep = step({
      step: 3,
      kind: "tool",
      name: "kb_search",
      detail: { toolCallId: "call-1", ragxTraceId: "91391fd1931d4e87d63f5aaa0e2c52f7" },
      traceUrl: TRACE_URL,
    });
    render(withIntl(<StepDetail step={toolStep} station={tool()} />));
    expect(screen.getByText("hoàn tiền trong bao nhiêu ngày")).toBeInTheDocument();
    expect(screen.getByText(/chinh-sach-hoan-tien-2026\.pdf/)).toBeInTheDocument();
    expect(screen.getByText("0.82")).toBeInTheDocument();
    const link = screen.getByRole("link", { name: en.inspector.openTrace });
    expect(link).toHaveAttribute("href", TRACE_URL);
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noreferrer");
  });

  it("writes the chunk score with the UI locale's decimal separator", () => {
    const toolStep = step({ step: 3, kind: "tool", name: "kb_search", detail: { toolCallId: "call-1" } });
    render(withVietnamese(<StepDetail step={toolStep} station={tool()} />));
    expect(screen.getByText("0,82")).toBeInTheDocument();
    expect(screen.queryByText("0.82")).not.toBeInTheDocument();
  });

  it("tells that core keeps no rewritten text and the Phoenix trace has it only with content tracing", () => {
    const rewrite = step({ step: 4, kind: "rewrite", name: "kb_search", detail: { toolCallId: "call-1" } });
    render(withIntl(<StepDetail step={rewrite} station={tool()} />));
    const note = screen.getByText(en.inspector.rewriteRetried);
    expect(note).toHaveTextContent(/Core does not keep the rewritten text/);
    expect(note).toHaveTextContent(/Phoenix trace shows it only when ragx content tracing is on/);
    expect(note.textContent).not.toMatch(/RAG_/);
  });

  it("shows no Phoenix link without a trace url", () => {
    const toolStep = step({ step: 3, kind: "tool", name: "kb_search", detail: { toolCallId: "call-1" } });
    render(withIntl(<StepDetail step={toolStep} station={tool()} />));
    expect(screen.queryByRole("link", { name: en.inspector.openTrace })).not.toBeInTheDocument();
  });

  it("joins a rewrite step to the same call and says the search ran again", () => {
    const rewrite = step({
      step: 4,
      kind: "rewrite",
      name: "kb_search",
      detail: { toolCallId: "call-1", ragxTraceId: "91391fd1931d4e87d63f5aaa0e2c52f7" },
      traceUrl: TRACE_URL,
    });
    render(withIntl(<StepDetail step={rewrite} station={tool()} />));
    expect(screen.getByText("hoàn tiền trong bao nhiêu ngày")).toBeInTheDocument();
    expect(screen.getByText(en.inspector.rewriteRetried)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: en.inspector.openTrace })).toHaveAttribute("href", TRACE_URL);
  });

  it("says a follow-up rewrite produced a standalone question, in both languages", () => {
    const followUp = step({ step: 2, kind: "rewrite", detail: { kind: "followup", standalone: false } });
    const { unmount } = render(withIntl(<StepDetail step={followUp} station={undefined} />));
    expect(screen.getByText(en.inspector.followUpRewritten)).toBeInTheDocument();
    expect(screen.queryByText(en.inspector.followUpStandalone)).not.toBeInTheDocument();
    expect(screen.queryByText(en.inspector.rewriteRetried)).not.toBeInTheDocument();
    expect(screen.queryByText(en.inspector.rewriteSkipped)).not.toBeInTheDocument();
    unmount();
    render(withVietnamese(<StepDetail step={followUp} station={undefined} />));
    expect(screen.getByText(vi.inspector.followUpRewritten)).toBeInTheDocument();
    expect(vi.inspector.followUpRewritten).toMatch(/^Câu độc lập/);
  });

  it("says a question that was already standalone got no hint", () => {
    const followUp = step({ step: 2, kind: "rewrite", detail: { kind: "followup", standalone: true } });
    render(withVietnamese(<StepDetail step={followUp} station={undefined} />));
    expect(screen.getByText(vi.inspector.followUpStandalone)).toBeInTheDocument();
    expect(vi.inspector.followUpStandalone).toMatch(/^Đã độc lập/);
    expect(screen.queryByText(vi.inspector.followUpRewritten)).not.toBeInTheDocument();
  });

  it("names the two rewrites apart in the waterfall and keeps the follow-up off the KB line", () => {
    const steps = [
      step({ step: 1, kind: "rewrite", detail: { kind: "followup", standalone: false } }),
      step({
        step: 2,
        kind: "rewrite",
        name: "kb_search",
        detail: { kind: "corrective", toolCallId: "call-1" },
      }),
      step({ step: 3, kind: "rewrite", name: "kb_search", detail: { toolCallId: "call-1" } }), // a run from before 6.2-2
    ];
    const { unmount, container } = render(
      withVietnamese(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />),
    );
    expect(screen.getByText("Viết lại câu nối tiếp")).toBeInTheDocument();
    expect(screen.getByText("Viết lại khi không có kết quả")).toBeInTheDocument();
    expect(screen.getByText(vi.inspector.kind.rewrite)).toBeInTheDocument();
    const bars = [...container.querySelectorAll<HTMLElement>('[data-slot="step-bar"]')];
    expect(bars[0]?.className).not.toBe(bars[1]?.className); // the follow-up is a model call, the corrective one a KB search
    expect(bars[1]?.className).toBe(bars[2]?.className);
    unmount();
    render(withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />));
    expect(screen.getByText(en.inspector.kind.followup)).toBeInTheDocument();
    expect(screen.getByText(en.inspector.kind.corrective)).toBeInTheDocument();
  });

  it("names the model call that wrote a flagged answer again, and no other model step", () => {
    const steps = [
      step({ step: 1, kind: "model", detail: { toolsOffered: ["kb_search"] } }),
      step({ step: 2, kind: "model", detail: { toolsOffered: [], regenerate: true } }),
    ];
    const { unmount } = render(
      withVietnamese(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />),
    );
    expect(screen.getAllByText(vi.inspector.kind.model)).toHaveLength(1);
    expect(screen.getByText(vi.inspector.kind.regenerate)).toBeInTheDocument();
    unmount();
    render(withIntl(<InspectorWaterfall inspection={inspection(steps)} stations={[]} />));
    expect(screen.getByText(en.inspector.kind.regenerate)).toBeInTheDocument();
  });

  it("shows how many citation pairs were checked and flagged", () => {
    const check = step({ step: 5, kind: "citation_check", detail: { pairs: 2, flagged: 1 } });
    render(withIntl(<StepDetail step={check} station={undefined} />));
    expect(screen.getByText("2 pairs checked, 1 flagged")).toBeInTheDocument();
  });
});

describe("approval chain links", () => {
  const PARENT = "7a1f0c52-0000-4000-8000-00000000aaaa";
  const CHILD = "7a1f0c52-0000-4000-8000-00000000bbbb";

  it("a continuation links back to the parked run it resumed, and opens it on click", async () => {
    const onOpenRun = vitest.fn();
    render(
      withIntl(
        <InspectorWaterfall
          inspection={inspection([], { resumedFromRunId: PARENT })}
          stations={[]}
          onOpenRun={onOpenRun}
        />,
      ),
    );
    await userEvent.click(screen.getByRole("button", { name: /Continues run 7a1f0c52/ }));
    expect(onOpenRun).toHaveBeenCalledExactlyOnceWith(PARENT);
  });

  it("keeps a 44px touch target below md", () => {
    render(
      withIntl(
        <InspectorWaterfall
          inspection={inspection([], { resumedFromRunId: PARENT })}
          stations={[]}
          onOpenRun={vitest.fn()}
        />,
      ),
    );
    expect(screen.getByRole("button", { name: /Continues run/ })).toHaveClass("max-md:min-h-11");
  });

  it("a resumed run links forward to the run that continued it", async () => {
    const onOpenRun = vitest.fn();
    render(
      withIntl(
        <InspectorWaterfall
          inspection={inspection([], { status: "resumed", resumedByRunId: CHILD })}
          stations={[]}
          onOpenRun={onOpenRun}
        />,
      ),
    );
    await userEvent.click(screen.getByRole("button", { name: /Continued by run 7a1f0c52/ }));
    expect(onOpenRun).toHaveBeenCalledExactlyOnceWith(CHILD);
  });

  it("an ordinary run shows no chain links, and without a handler they are plain text", () => {
    const { unmount } = render(
      withIntl(<InspectorWaterfall inspection={inspection([])} stations={[]} onOpenRun={vitest.fn()} />),
    );
    expect(screen.queryByText(/Continues run|Continued by run/)).toBeNull();
    unmount();
    render(
      withIntl(
        <InspectorWaterfall inspection={inspection([], { resumedFromRunId: PARENT })} stations={[]} />,
      ),
    );
    expect(screen.getByText(/Continues run 7a1f0c52/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Continues run/ })).toBeNull();
  });

  it("reads in Vietnamese", () => {
    render(
      withVietnamese(
        <InspectorWaterfall
          inspection={inspection([], { resumedFromRunId: PARENT })}
          stations={[]}
          onOpenRun={vitest.fn()}
        />,
      ),
    );
    expect(screen.getByRole("button", { name: /Tiếp tục từ lượt chạy 7a1f0c52/ })).toBeInTheDocument();
  });
});

describe("a member without usage.read", () => {
  it("renders the inspector when core sends no costUsd anywhere, and states no cost", () => {
    const run: Partial<RunInspection["run"]> = { ...inspection([]).run };
    delete run.costUsd;
    const bare: Partial<InspectedStep> = step({ step: 1, kind: "model", name: "chat", calls: 1 });
    delete bare.costUsd;
    render(
      withIntl(
        <InspectorWaterfall
          inspection={{ run, steps: [bare], unpricedCalls: 0 } as RunInspection}
          stations={[]}
        />,
      ),
    );

    expect(screen.getByRole("button", { name: /chat/i })).toBeInTheDocument();
    expect(screen.queryByText(/\$\d/)).not.toBeInTheDocument();
    expect(screen.queryByText(en.common.costUnknown)).not.toBeInTheDocument();
    // No "Cost" column and no "–" placeholder either: the figure does not exist for this viewer.
    expect(screen.queryByText(en.evidence.cost)).not.toBeInTheDocument();
  });
});
