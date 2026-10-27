import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { DeadLetter, DeadLetterSourceList, IngestSummary } from "@/lib/core/types";
import en from "@/messages/en.json";

import { IngestHealth } from "./IngestHealth";
import { JobsView } from "./JobsView";

// jsdom has no canvas.
vi.mock("@/components/Orb", () => ({ Orb: () => <span data-testid="orb" /> }));

const listDeadLetters = vi.fn();
const replayDeadLetters = vi.fn();
const discardDeadLetter = vi.fn();
vi.mock("./api", () => ({
  listDeadLetters: (...a: unknown[]) => listDeadLetters(...a),
  replayDeadLetters: (...a: unknown[]) => replayDeadLetters(...a),
  discardDeadLetter: (...a: unknown[]) => discardDeadLetter(...a),
}));
const notify = { success: vi.fn(), info: vi.fn(), error: vi.fn(), problem: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ORG = "3f2b7c1e-5a4d-4b8e-9c10-6d2f8a1b0e01";
const CORE = "core:chat.runs";
const INGEST = "ragx:thomas.ingest.requested";
const PURGE = "ragx:thomas.kb.purge.requested";

function entry(over: Partial<DeadLetter> & Pick<DeadLetter, "source" | "entryId">): DeadLetter {
  const core = over.source === CORE;
  return {
    stream: over.source.split(":")[1] ?? "",
    failedAt: "2026-10-25T09:00:00Z",
    errorCode: core ? "RUN_DEADLINE_EXCEEDED" : "INGEST_PARSE_FAILED",
    deliveries: 3,
    requestId: "req_aaaaaaaa-1111-4222-8333-444444444444",
    ids: core ? { runId: "run-1", conversationId: "conv-1" } : { fileId: "file-1", kbId: "kb-1" },
    replayable: !core,
    ...over,
  };
}

const sources = (): DeadLetterSourceList[] => [
  { source: CORE, status: "ok", entries: [entry({ source: CORE, entryId: "1730000000000-0" })] },
  {
    source: INGEST,
    status: "ok",
    entries: [
      entry({ source: INGEST, entryId: "1730000001000-0" }),
      entry({ source: INGEST, entryId: "1730000002000-0" }),
    ],
  },
  { source: PURGE, status: "ok", entries: [] },
];

function withIntl(node: ReactNode) {
  return (
    <NextIntlClientProvider locale="en" messages={en}>
      {node}
    </NextIntlClientProvider>
  );
}

const sectionOf = (name: string) => screen.getByRole("region", { name });

beforeEach(() => {
  vi.clearAllMocks();
});

describe("JobsView", () => {
  it("groups by source, Replay hidden for core entries with the explanatory note", () => {
    render(withIntl(<JobsView orgId={ORG} initial={sources()} />));
    const core = sectionOf(en.jobs.sources.chatRuns);
    expect(within(core).getByText(en.jobs.coreNote)).toBeInTheDocument();
    expect(
      within(core).queryByRole("button", { name: new RegExp(`^${en.jobs.replay}`) }),
    ).not.toBeInTheDocument();
    expect(within(core).getByRole("button", { name: new RegExp(`^${en.jobs.discard}`) })).toBeInTheDocument();

    const ingest = sectionOf(en.jobs.sources.ingest);
    expect(within(ingest).queryByText(en.jobs.coreNote)).not.toBeInTheDocument();
    expect(within(ingest).getAllByRole("button", { name: new RegExp(`^${en.jobs.replay}$`) })).toHaveLength(
      2,
    );
    expect(within(ingest).getByRole("button", { name: en.jobs.replayAll })).toBeInTheDocument();
    expect(within(sectionOf(en.jobs.sources.kbPurge)).getByText(en.jobs.empty)).toBeInTheDocument();
  });

  it("shows a failed source", () => {
    const list = sources();
    list[1] = {
      source: INGEST,
      status: "unavailable",
      requestId: "req_deadbeef-0000-4000-8000-000000000001",
      entries: [],
    };
    render(withIntl(<JobsView orgId={ORG} initial={list} />));
    const failed = sectionOf(en.jobs.sources.ingest);
    expect(within(failed).getByText(en.jobs.unavailable)).toBeInTheDocument();
    expect(within(failed).getByText(/req_deadbeef-0000-4000-8000-000000000001/)).toBeInTheDocument();
    expect(within(failed).queryByRole("button", { name: en.jobs.replayAll })).not.toBeInTheDocument();
    // A source that could not be read never says "no failed jobs"; core's own entry is still listed.
    expect(within(failed).queryByText(en.jobs.empty)).not.toBeInTheDocument();
    expect(
      within(sectionOf(en.jobs.sources.chatRuns)).getByText("RUN_DEADLINE_EXCEEDED"),
    ).toBeInTheDocument();
  });

  it("Replay all asks for confirmation and reports the replayed count", async () => {
    const user = userEvent.setup();
    replayDeadLetters.mockResolvedValue({ replayed: 2 });
    const after = sources();
    after[1] = { source: INGEST, status: "ok", entries: [] };
    listDeadLetters.mockResolvedValue(after);
    render(withIntl(<JobsView orgId={ORG} initial={sources()} />));

    await user.click(
      within(sectionOf(en.jobs.sources.ingest)).getByRole("button", { name: en.jobs.replayAll }),
    );
    expect(replayDeadLetters).not.toHaveBeenCalled();
    const dialog = await screen.findByRole("alertdialog");
    await user.click(within(dialog).getByRole("button", { name: en.jobs.replayAll }));

    expect(replayDeadLetters).toHaveBeenCalledExactlyOnceWith(ORG, { source: INGEST, entryIds: null }, "en");
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith("2 jobs replayed"));
    await vi.waitFor(() =>
      expect(within(sectionOf(en.jobs.sources.ingest)).getByText(en.jobs.empty)).toBeInTheDocument(),
    );
  });

  it("replays one entry by id", async () => {
    const user = userEvent.setup();
    replayDeadLetters.mockResolvedValue({ replayed: 1 });
    listDeadLetters.mockResolvedValue(sources());
    render(withIntl(<JobsView orgId={ORG} initial={sources()} />));
    const [first] = within(sectionOf(en.jobs.sources.ingest)).getAllByRole("button", {
      name: new RegExp(`^${en.jobs.replay}$`),
    });
    await user.click(first as HTMLElement);
    expect(replayDeadLetters).toHaveBeenCalledExactlyOnceWith(
      ORG,
      { source: INGEST, entryIds: ["1730000001000-0"] },
      "en",
    );
  });

  it("discards an entry after confirmation and reloads when it is already gone", async () => {
    const user = userEvent.setup();
    discardDeadLetter.mockResolvedValue(undefined);
    listDeadLetters.mockResolvedValue(sources());
    render(withIntl(<JobsView orgId={ORG} initial={sources()} />));
    await user.click(
      within(sectionOf(en.jobs.sources.chatRuns)).getByRole("button", {
        name: new RegExp(`^${en.jobs.discard}`),
      }),
    );
    const dialog = await screen.findByRole("alertdialog");
    await user.click(within(dialog).getByRole("button", { name: en.jobs.discard }));
    expect(discardDeadLetter).toHaveBeenCalledExactlyOnceWith(ORG, CORE, "1730000000000-0", "en");
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith(en.jobs.discarded));
    expect(listDeadLetters).toHaveBeenCalled();
  });
});

describe("IngestHealth", () => {
  const summary: IngestSummary = {
    byStatus: { ready: 12, failed: 2, parsing: 1, degraded: 1 },
    oldestPendingAt: "2026-10-25T08:30:00Z",
  };

  it("renders counts by status with FileStatusBadge colours", () => {
    render(withIntl(<IngestHealth summary={{ ok: true, data: summary }} orgName="Công ty Demo" />));
    const ready = screen.getAllByText(en.kb.status.ready);
    expect(ready.every((badge) => badge.getAttribute("data-variant") === "success")).toBe(true);
    expect(ready).toHaveLength(2);
    expect(screen.getByText(en.kb.status.failed)).toHaveAttribute("data-variant", "destructive");
    expect(screen.getByText("12")).toBeInTheDocument();
    expect(screen.getByText("2")).toBeInTheDocument();
    expect(screen.getByText(en.kb.status.parsing)).toBeInTheDocument();
    expect(screen.getByText(/Oct 25, 2026/)).toBeInTheDocument();
  });

  it("says when the read failed instead of showing zeros", () => {
    render(
      withIntl(
        <IngestHealth
          summary={{ ok: false, message: "Internal error", requestId: "req_1" }}
          orgName="Công ty Demo"
        />,
      ),
    );
    expect(screen.getByText(en.jobs.ingest.loadFailed)).toBeInTheDocument();
    expect(screen.getByText(/req_1/)).toBeInTheDocument();
  });
});
