import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { RunInspection } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import en from "@/messages/en.json";
import viMessages from "@/messages/vi.json";

import type { Station } from "../run-view";
import { RunInspector } from "./RunInspector";

const getInspection = vi.fn();
vi.mock("@/features/inspector/api", () => ({
  getInspection: (...a: unknown[]) => getInspection(...a),
}));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ORG = "3f2b7c1e-5a4d-4b8e-9c10-6d2f8a1b0e01";
const RUN = "1ecd5ca9-0691-4b56-8423-71053446c4dd";

const stations: Station[] = [
  {
    kind: "tool",
    id: "call-1",
    name: "kb_search",
    title: "kb_search",
    line: "kb",
    source: "Chính sách nội bộ",
    state: "done",
    input: { query: "hoàn tiền" },
    ownerApproved: false,
    durationMs: 620,
  },
];

const inspection: RunInspection = {
  run: {
    id: RUN,
    conversationId: "13de5925-a2f5-4631-828b-804cda59f9f2",
    assistantMessageId: "d41d982c-b170-4329-b5b6-f19ad888a8fa",
    status: "completed",
    route: "kb",
    modelRef: "m",
    errorCode: "",
    inputTokens: 10,
    outputTokens: 5,
    costUsd: 0.001,
    startedAt: "2026-10-25T09:00:00Z",
    finishedAt: "2026-10-25T09:00:10Z",
    requestId: "req_4108c411-d1aa-4469-8556-87080013b0d7",
  },
  steps: [
    {
      step: 1,
      kind: "tool",
      name: "kb_search",
      outcome: "success",
      errorCode: "",
      inputTokens: 0,
      outputTokens: 0,
      durationMs: 620,
      startedAt: "2026-10-25T09:00:01Z",
      detail: { toolCallId: "call-1" },
      costUsd: null,
      costSource: "",
      calls: 0,
      attempts: 0,
      traceUrl: "",
    },
  ],
  unpricedCalls: 0,
};

function withIntl(node: ReactNode, locale = "en") {
  return (
    <NextIntlClientProvider locale={locale} messages={locale === "vi" ? viMessages : en}>
      {node}
    </NextIntlClientProvider>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("RunInspector", () => {
  it("keeps the station table while the run streams and asks core for nothing", () => {
    render(
      withIntl(<RunInspector orgId={ORG} active live stations={stations} usage={undefined} runId={RUN} />),
    );
    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(getInspection).not.toHaveBeenCalled();
  });

  it("draws the waterfall from core once the run is settled", async () => {
    getInspection.mockResolvedValue(inspection);
    render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    expect(getInspection).toHaveBeenCalledWith(ORG, RUN, "en");
    expect(await screen.findByRole("button", { name: /kb_search/ })).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("follows a chain link to the other run of an approval and reads that run from core", async () => {
    const user = userEvent.setup();
    const CHILD = "9b2e4d10-1111-4222-8333-444455556666";
    getInspection.mockResolvedValueOnce({
      ...inspection,
      run: { ...inspection.run, status: "resumed", resumedByRunId: CHILD },
    });
    render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    getInspection.mockResolvedValueOnce({
      ...inspection,
      run: { ...inspection.run, id: CHILD, resumedFromRunId: RUN },
    });
    await user.click(await screen.findByRole("button", { name: /Continued by run 9b2e4d10/ }));
    expect(getInspection).toHaveBeenLastCalledWith(ORG, CHILD, "en");
    // The continuation names its parent: the chain can be walked back.
    expect(await screen.findByRole("button", { name: /Continues run 1ecd5ca9/ })).toBeInTheDocument();
  });

  it("goes back to the message's own run when the thread's run changes", async () => {
    const user = userEvent.setup();
    const CHILD = "9b2e4d10-1111-4222-8333-444455556666";
    getInspection.mockResolvedValue({
      ...inspection,
      run: { ...inspection.run, status: "resumed", resumedByRunId: CHILD },
    });
    const view = (runId: string) =>
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={runId} />,
      );
    const { rerender } = render(view(RUN));
    await user.click(await screen.findByRole("button", { name: /Continued by run 9b2e4d10/ }));
    rerender(view("another-run"));
    expect(getInspection).toHaveBeenLastCalledWith(ORG, "another-run", "en");
  });

  it("falls back to the station table with the request id and a retry when core fails", async () => {
    const user = userEvent.setup();
    getInspection.mockRejectedValueOnce(
      new ApiError(ErrorCode.INTERNAL_ERROR, "Internal error", 500, undefined, "req_failed-1"),
    );
    render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    expect(await screen.findByText(en.inspector.loadFailed)).toBeInTheDocument();
    expect(screen.getByText(/req_failed-1/)).toBeInTheDocument();
    expect(screen.getByRole("table")).toBeInTheDocument();
    getInspection.mockResolvedValueOnce(inspection);
    await user.click(screen.getByRole("button", { name: en.common.retry }));
    expect(await screen.findByRole("button", { name: /kb_search/ })).toBeInTheDocument();
  });

  it("keeps the station table for a message that carries no run id", () => {
    render(
      withIntl(
        <RunInspector
          orgId={ORG}
          active
          live={false}
          stations={stations}
          usage={undefined}
          runId={undefined}
        />,
      ),
    );
    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(getInspection).not.toHaveBeenCalled();
  });

  it("refetches an open run until core returns a terminal inspection", async () => {
    vi.useFakeTimers();
    const running = {
      ...inspection,
      run: { ...inspection.run, status: "running" as const, finishedAt: null },
    };
    getInspection.mockResolvedValueOnce(running).mockResolvedValueOnce(inspection);
    render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    await act(async () => {});
    expect(screen.getByText(en.inspector.updating)).toBeInTheDocument();
    expect(getInspection).toHaveBeenCalledTimes(1);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });

    expect(getInspection).toHaveBeenCalledTimes(2);
    expect(screen.queryByText(en.inspector.updating)).not.toBeInTheDocument();
    vi.useRealTimers();
  });

  it("stops polling at the bounded attempt cap and keeps the updating state", async () => {
    vi.useFakeTimers();
    const running = {
      ...inspection,
      run: { ...inspection.run, status: "running" as const, finishedAt: null },
    };
    getInspection.mockResolvedValue(running);
    render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    await act(async () => {});
    for (let attempt = 0; attempt < 4; attempt += 1) {
      await act(async () => {
        await vi.runOnlyPendingTimersAsync();
      });
    }

    expect(getInspection).toHaveBeenCalledTimes(4);
    expect(screen.getByText(en.inspector.updating)).toBeInTheDocument();
    vi.useRealTimers();
  });

  it("uses neutral loading copy while the first terminal inspection is pending", async () => {
    let resolveInspection!: (value: RunInspection) => void;
    getInspection.mockReturnValueOnce(
      new Promise<RunInspection>((resolve) => {
        resolveInspection = resolve;
      }),
    );
    const view = render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );

    expect(await screen.findByText(en.inspector.loading)).toBeInTheDocument();
    expect(screen.queryByText(en.inspector.updating)).not.toBeInTheDocument();

    await act(async () => resolveInspection(inspection));
    expect(await screen.findByRole("button", { name: /kb_search/ })).toBeInTheDocument();
    view.unmount();
  });

  it("stops scheduled polling when the panel becomes inactive or unmounts", async () => {
    vi.useFakeTimers();
    const running = {
      ...inspection,
      run: { ...inspection.run, status: "running" as const, finishedAt: null },
    };
    getInspection.mockResolvedValue(running);
    const view = render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    await act(async () => {});
    expect(vi.getTimerCount()).toBe(1);
    view.rerender(
      withIntl(
        <RunInspector
          orgId={ORG}
          active={false}
          live={false}
          stations={stations}
          usage={undefined}
          runId={RUN}
        />,
      ),
    );
    expect(vi.getTimerCount()).toBe(0);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000);
    });
    expect(getInspection).toHaveBeenCalledTimes(1);

    view.rerender(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={stations} usage={undefined} runId={RUN} />,
      ),
    );
    await act(async () => {});
    expect(vi.getTimerCount()).toBe(1);
    view.unmount();
    expect(vi.getTimerCount()).toBe(0);
    vi.useRealTimers();
  });
});

describe("translated router routes", () => {
  it.each([
    ["en", "kb", "Search documents"],
    ["vi", "kb", "Tra tài liệu"],
    ["en", "smalltalk", "Conversation"],
    ["vi", "smalltalk", "Trò chuyện"],
    ["en", "tool", "Action"],
    ["vi", "tool", "Thao tác"],
    ["en", "out_of_scope", "Out of scope"],
    ["vi", "out_of_scope", "Ngoài phạm vi"],
    ["en", "future_route", "Other route"],
    ["vi", "future_route", "Hướng xử lý khác"],
  ])("translates %s %s in the waterfall and opened detail", async (locale, route, label) => {
    const user = userEvent.setup();
    getInspection.mockResolvedValueOnce({
      ...inspection,
      steps: [{ ...inspection.steps[0], kind: "router", name: route, detail: { route } }],
    });
    const view = render(
      withIntl(
        <RunInspector orgId={ORG} active live={false} stations={[]} usage={undefined} runId={RUN} />,
        locale,
      ),
    );
    const row = await screen.findByRole("button", { name: new RegExp(label) });
    expect(row).toHaveTextContent(label);
    expect(row.querySelector("[title]")).toHaveAttribute("title", label);
    await user.click(row);
    expect(
      screen.getByText((locale === "vi" ? viMessages : en).inspector.routerRoute.replace("{route}", label)),
    ).toBeInTheDocument();
    expect(view.container.textContent).not.toContain(route);
    view.unmount();
  });
});
