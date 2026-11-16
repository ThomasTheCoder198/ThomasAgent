import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import type { ChatMessage } from "../contract";
import { AssistantMessage } from "./AssistantMessage";
import { HeroSources } from "./ChatHero";
import { NarrationEvidenceContext, NarrationNote } from "./NarrationNote";

const orbs = vi.hoisted(() => vi.fn());
vi.mock("@/components/Orb", () => ({
  Orb: (props: Record<string, unknown>) => {
    orbs(props);
    return null;
  },
}));

const handlers = { onCite: vi.fn(), onDecide: vi.fn(), onInspect: vi.fn() };

function renderIntl(ui: React.ReactNode) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {ui}
    </NextIntlClientProvider>,
  );
}

describe("AssistantMessage", () => {
  it.each(["mcp_unavailable", "composio_unavailable"])("keeps %s outside folded steps", async (key) => {
    const message: ChatMessage = {
      id: "warning",
      role: "assistant",
      parts: [
        { type: "data-status", data: { key, label: "Source could not be reached." } },
        { type: "text", text: "Partial answer.", state: "done" },
      ],
    };
    renderIntl(<AssistantMessage message={message} streaming={false} {...handlers} />);
    const notice = screen.getByText("Source could not be reached.");
    expect(notice.closest("[inert]")).toBeNull();
    expect(notice).toBeVisible();
    await userEvent.click(screen.getByRole("button", { expanded: false }));
    expect(screen.getAllByText("Source could not be reached.")).toHaveLength(1);
  });
  it("shows one announced thinking line before the first part arrives", () => {
    orbs.mockClear();
    renderIntl(
      <AssistantMessage message={{ id: "a", role: "assistant", parts: [] }} streaming {...handlers} />,
    );
    expect(screen.getByRole("status")).toHaveTextContent("Thinking…");
    expect(orbs).toHaveBeenCalledWith(expect.objectContaining({ state: "solving", size: 32 }));
  });

  it("puts a tinted orb on the live tool station", () => {
    orbs.mockClear();
    const message: ChatMessage = {
      id: "a",
      role: "assistant",
      parts: [
        {
          type: "dynamic-tool",
          toolName: "kb_search",
          toolCallId: "k1",
          state: "input-available",
          input: { query: "refund" },
          toolMetadata: { line: "kb", source: "Policy" },
        },
      ],
    };
    renderIntl(<AssistantMessage message={message} streaming {...handlers} />);
    expect(orbs).toHaveBeenCalledWith(expect.objectContaining({ state: "searching", size: 20 }));
  });

  it("offers copy, inspect and regenerate on a finished answer", () => {
    const message: ChatMessage = {
      id: "a",
      role: "assistant",
      parts: [{ type: "text", text: "Done.", state: "done" }],
    };
    renderIntl(<AssistantMessage message={message} streaming={false} onRegenerate={vi.fn()} {...handlers} />);
    for (const name of ["Copy", "Retry", "Open Run Inspector"]) {
      expect(screen.getByRole("button", { name })).toBeInTheDocument();
    }
  });
});

describe("AssistantMessage thinking indicator", () => {
  const finishedSearch: ChatMessage["parts"][number] = {
    type: "dynamic-tool",
    toolName: "kb_search",
    toolCallId: "k1",
    state: "output-available",
    input: { query: "refund" },
    output: { results: [], insufficientEvidence: true },
    toolMetadata: { line: "kb", source: "Policy" },
  };
  const messageOf = (parts: ChatMessage["parts"]): ChatMessage => ({ id: "a", role: "assistant", parts });

  it("announces one thinking row on the run line after a tool station finished", () => {
    orbs.mockClear();
    renderIntl(<AssistantMessage message={messageOf([finishedSearch])} streaming {...handlers} />);
    const row = screen.getByRole("status");
    expect(row).toHaveTextContent("Thinking…");
    expect(row).toHaveAttribute("aria-live", "polite");
    expect(screen.getByRole("list")).toContainElement(row);
    // The finished tool keeps its roundel; the only orb is the thinking row's.
    expect(orbs).toHaveBeenCalledTimes(1);
    expect(orbs).toHaveBeenCalledWith(expect.objectContaining({ state: "solving", size: 20 }));
  });

  it("keeps drawing it under reduced motion: the orb is slowed, never swapped for nothing", () => {
    const matchMedia = vi.fn((query: string) => ({
      matches: query.includes("reduce"),
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }));
    vi.stubGlobal("matchMedia", matchMedia);
    orbs.mockClear();
    renderIntl(<AssistantMessage message={messageOf([finishedSearch])} streaming {...handlers} />);
    vi.unstubAllGlobals();
    expect(screen.getByRole("status")).toHaveTextContent("Thinking…");
    expect(orbs).toHaveBeenCalledWith(expect.objectContaining({ state: "solving" }));
  });

  it("is not drawn while a tool runs, reasoning streams or text streams", () => {
    for (const part of [
      { ...finishedSearch, state: "input-available" },
      { type: "reasoning", id: "r", text: "Pl", state: "streaming" },
      { type: "text", text: "Đáp", state: "streaming" },
    ] as ChatMessage["parts"]) {
      const { unmount } = renderIntl(
        <AssistantMessage message={messageOf([part])} streaming {...handlers} />,
      );
      expect(screen.queryByRole("status")).toBeNull();
      unmount();
    }
  });

  it("is not drawn on a settled message", () => {
    renderIntl(<AssistantMessage message={messageOf([finishedSearch])} streaming={false} {...handlers} />);
    expect(screen.queryByRole("status")).toBeNull();
  });
});

describe("AssistantMessage citations, flags and compaction", () => {
  const cited = (extra: ChatMessage["parts"] = []): ChatMessage => ({
    id: "a9",
    role: "assistant",
    parts: [
      {
        type: "source-document",
        sourceId: "S1",
        mediaType: "application/pdf",
        title: "§1",
        filename: "a.pdf",
      },
      { type: "text", text: "Giá 500k [1].", state: "done" },
      ...extra,
    ],
  });

  it("marks flagged pills and counts them under the answer", () => {
    renderIntl(
      <AssistantMessage
        message={cited([
          {
            type: "data-citations",
            id: "f",
            data: { flags: [{ sourceId: "S1", claim: "Giá 500k", probability: 0.1 }] },
          },
        ])}
        streaming={false}
        {...handlers}
      />,
    );
    expect(screen.getByRole("button", { name: /^Source 1: .*may not match/ })).toBeVisible();
    expect(screen.getByText(/1 citation may not match/)).toBeVisible();
  });

  // The pill splits an answer's text node, so a paragraph is found by its whole text.
  const paragraph = (text: string) =>
    screen.queryByText((_, element) => element?.tagName === "P" && element.textContent.startsWith(text));

  it("keeps the flagged answer and offers the regenerated one in a collapsed block", async () => {
    const user = userEvent.setup();
    renderIntl(
      <AssistantMessage
        message={cited([
          {
            type: "data-citations",
            id: "f",
            data: { flags: [{ sourceId: "S1", claim: "Giá 500k", probability: 0.1 }] },
          },
          {
            type: "data-citation-regenerated",
            id: "r",
            data: { ofMessageId: "a9", text: "Giá 400k [1].", flagsBefore: 1, flagsAfter: 0 },
          },
        ])}
        streaming={false}
        {...handlers}
      />,
    );
    expect(paragraph("Giá 500k")).toBeVisible();
    const toggle = screen.getByRole("button", { name: "Answer checked again" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(paragraph("Giá 400k")).toBeNull();
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(paragraph("Giá 400k")).toBeVisible();
    expect(paragraph("Giá 500k")).toBeVisible();
  });

  it("draws an unflagged pill plainly and says nothing about flags", () => {
    renderIntl(<AssistantMessage message={cited()} streaming={false} {...handlers} />);
    expect(screen.getByRole("button", { name: /^Source 1: / })).not.toHaveAccessibleName(/may not match/);
    expect(screen.queryByText(/may not match/)).toBeNull();
  });

  it("tells the reader older turns were summarized", () => {
    renderIntl(
      <AssistantMessage
        message={cited([{ type: "data-compaction", id: "c", data: { summarizedTurns: 6 } }])}
        streaming={false}
        {...handlers}
      />,
    );
    expect(screen.getByText("Summarized 6 earlier turns to keep the context short.")).toBeVisible();
  });
});

describe("AssistantMessage after an approval continuation", () => {
  it("renders the parked turn and its continuation without a React key warning", () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => undefined);
    const message: ChatMessage = {
      id: "a1",
      role: "assistant",
      parts: [
        { type: "reasoning", id: "r1", text: "before the sign", state: "done" },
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
        { type: "reasoning", id: "r1", text: "after the sign", state: "done" },
        { type: "text", text: "Done", state: "done" },
      ],
    };
    renderIntl(<AssistantMessage message={message} streaming={false} {...handlers} />);
    const keyWarnings = errors.mock.calls.filter((call) => String(call[0]).includes("same key"));
    errors.mockRestore();
    expect(keyWarnings).toEqual([]);
  });
});

describe("HeroSources", () => {
  it("names every source the agent can reach", () => {
    renderIntl(<HeroSources />);
    const list = screen.getByRole("list", { name: "Tool sources" });
    expect(list).toHaveTextContent(/Model.*KB.*MCP.*Composio.*Apps/);
  });

  describe("live thinking trail", () => {
    const live: ChatMessage = {
      id: "live",
      role: "assistant",
      parts: [
        { type: "reasoning", id: "r1", text: "first idea", state: "done" },
        {
          type: "dynamic-tool",
          toolName: "kb_search",
          toolCallId: "k1",
          state: "output-available",
          input: { query: "leave policy" },
          output: { results: [] },
          toolMetadata: { line: "kb", source: "Policy" },
        },
        { type: "reasoning", id: "r2", text: "second idea", state: "streaming" },
      ],
    };

    it("shows only the newest step while streaming and opens the full trail behind Details", async () => {
      renderIntl(<AssistantMessage message={live} streaming {...handlers} />);
      expect(screen.getByText(/second idea/)).toBeVisible();
      expect(screen.queryByText(/first idea/)).toBeNull();
      const toggle = screen.getByRole("button", { name: /Details/ });
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(toggle).toHaveTextContent("3 steps");
      await userEvent.click(toggle);
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      expect(screen.getByText(/first idea/)).toBeVisible();
      expect(screen.getByRole("button", { name: /Hide details/ })).toBeVisible();
    });

    it("keeps the trail folded once the answer text starts streaming", () => {
      const answering: ChatMessage = {
        ...live,
        parts: [
          ...live.parts.slice(0, 2),
          { type: "reasoning", id: "r2", text: "second idea", state: "done" },
          { type: "text", text: "Partial answer", state: "streaming" },
        ],
      };
      renderIntl(<AssistantMessage message={answering} streaming {...handlers} />);
      expect(screen.queryByText(/first idea/)).toBeNull();
      expect(screen.getByRole("button", { name: /Details/ })).toHaveAttribute("aria-expanded", "false");
    });

    it("has no toggle for a single step", () => {
      const single = { ...live, parts: live.parts.slice(0, 1) };
      renderIntl(<AssistantMessage message={single} streaming {...handlers} />);
      expect(screen.queryByRole("button", { name: /Details/ })).toBeNull();
    });

    it("leaves a finished history message as it was (folded summary, nothing live)", () => {
      const done: ChatMessage = {
        ...live,
        parts: [...live.parts.slice(0, 2), { type: "text", text: "Answer.", state: "done" }],
      };
      renderIntl(<AssistantMessage message={done} streaming={false} {...handlers} />);
      expect(screen.queryByRole("button", { name: /^Details/ })).toBeNull();
      expect(screen.getByText("Answer.")).toBeVisible();
    });
  });
});

describe("AssistantMessage with text between tool rounds", () => {
  const tool = (id: string): ChatMessage["parts"][number] => ({
    type: "dynamic-tool",
    toolName: "kb_search",
    toolCallId: id,
    state: "output-available",
    input: { query: id },
    output: { results: [] },
    toolMetadata: { line: "kb", source: "Policy", durationMs: 1000 },
  });
  const interim = "I found nothing direct, let me look closer.";
  const parts: ChatMessage["parts"] = [
    { type: "reasoning", id: "r1", text: "first idea", state: "done" },
    tool("k1"),
    { type: "text", text: interim, state: "done" },
    tool("k2"),
    { type: "reasoning", id: "r2", text: "second idea", state: "done" },
    tool("k3"),
    { type: "text", text: "Final answer.", state: "done" },
  ];
  const message: ChatMessage = { id: "a", role: "assistant", parts };

  it("keeps every step, the interim text included, in one collapsed disclosure", async () => {
    const { container } = renderIntl(<AssistantMessage message={message} streaming={false} {...handlers} />);
    const toggles = screen.getAllByRole("button", { expanded: false });
    expect(toggles).toHaveLength(1);
    expect(toggles[0]).toHaveAccessibleName(/3 tool calls/);
    // One trail, and it is the folded one: nothing of the run is outside the disclosure.
    expect(container.querySelectorAll("ol")).toHaveLength(1);
    expect(screen.getByText(interim).closest("[inert]")).not.toBeNull();
    expect(screen.getByText(/second idea/).closest("[inert]")).not.toBeNull();
    expect(screen.getByText("Final answer.").closest("[inert]")).toBeNull();
    await userEvent.click(toggles[0]!);
    expect(toggles[0]).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText(interim).closest("[inert]")).toBeNull();
    expect(screen.getByText(interim)).toBeVisible();
    await userEvent.click(toggles[0]!);
    expect(toggles[0]).toHaveAttribute("aria-expanded", "false");
  });

  it("keeps the order of the trail: thought, search, note, search, thought, search", async () => {
    renderIntl(<AssistantMessage message={message} streaming={false} {...handlers} />);
    const items = screen.getAllByRole("listitem", { hidden: true });
    const text = items.map((item) => item.textContent ?? "");
    expect(text).toHaveLength(6);
    expect(text[0]).toContain("first idea");
    expect(text[2]).toContain(interim);
    expect(text[4]).toContain("second idea");
  });

  it("does not repeat the interim text in the copied answer", () => {
    renderIntl(<AssistantMessage message={message} streaming={false} {...handlers} />);
    expect(screen.getAllByText(interim)).toHaveLength(1);
  });

  it("shows one trail with one Details toggle while the run streams", () => {
    const { container } = renderIntl(
      <AssistantMessage
        message={{
          ...message,
          parts: [...parts.slice(0, 6), { type: "text", text: "Fin", state: "streaming" }],
        }}
        streaming
        {...handlers}
      />,
    );
    expect(screen.getAllByRole("button", { name: /Details/ })).toHaveLength(1);
    expect(screen.getByRole("button", { name: /Details/ })).toHaveTextContent("6 steps");
    expect(container.querySelectorAll("ol")).toHaveLength(1);
    expect(screen.queryByText(interim)).toBeNull();
  });
});

describe("AssistantMessage narration and cited answers", () => {
  const tool = (id: string, name = "kb_search"): ChatMessage["parts"][number] => ({
    type: "dynamic-tool",
    toolName: name,
    toolCallId: id,
    state: "output-available",
    input: {},
    output: { results: [] },
    toolMetadata: { line: name === "kb_search" ? "kb" : "app", source: "Policy" },
  });
  const source: ChatMessage["parts"][number] = {
    type: "source-document",
    sourceId: "S2",
    mediaType: "application/pdf",
    title: "§2",
    filename: "refund.pdf",
  };
  const table = "| Plan | Days |\n| --- | --- |\n| Pro | 30 [2] |";

  // The refund history core stored: reasoning, KB tools, the cited table, then another tool and a closing line.
  const refund: ChatMessage = {
    id: "refund",
    role: "assistant",
    parts: [
      { type: "reasoning", id: "r1", text: "look it up", state: "done" },
      tool("k1"),
      source,
      { type: "text", text: table, state: "done" },
      tool("l1", "linear_create_issue"),
      { type: "text", text: "Ticket filed.", state: "done" },
    ],
  };

  it("keeps every station in one disclosure and the cited table outside it, pills intact", () => {
    const { container } = renderIntl(<AssistantMessage message={refund} streaming={false} {...handlers} />);
    const toggle = screen.getByRole("button", { expanded: false });
    expect(toggle).toHaveAccessibleName(/2 tool calls/);
    expect(container.querySelectorAll("ol")).toHaveLength(1);
    const cell = screen.getAllByRole("cell").at(-1)!;
    expect(cell.closest("[inert]")).toBeNull();
    expect(within(cell).getByRole("button", { name: /^Source 2: / })).toBeVisible();
    expect(cell.closest("table")?.parentElement).toHaveClass("overflow-x-auto");
    expect(screen.getByText("Ticket filed.")).toBeVisible();
  });

  it("draws the model's interim sentence, bold included, as a muted step inside the disclosure", () => {
    const jev: ChatMessage = {
      id: "jev",
      role: "assistant",
      parts: [
        tool("k1"),
        { type: "text", text: "I found **nothing direct**, searching again.", state: "done" },
        tool("k2"),
        { type: "text", text: "Final.", state: "done" },
      ],
    };
    renderIntl(<AssistantMessage message={jev} streaming={false} {...handlers} />);
    const bold = screen.getByText("nothing direct");
    expect(bold.tagName).toBe("STRONG");
    expect(bold.closest("[inert]")).not.toBeNull();
    expect(screen.getByText("Final.").closest("[inert]")).toBeNull();
  });

  it("renders a citation marker that reaches the narration step as a pill, never as raw text", () => {
    renderIntl(
      <NarrationEvidenceContext.Provider
        value={{
          citations: [{ n: 2, sourceId: "S2", title: "§2", fileName: "refund.pdf", locator: undefined }],
          flagged: new Set(),
          onCite: vi.fn(),
        }}
      >
        <NarrationNote text="Refunds take 30 days [2]." />
      </NarrationEvidenceContext.Provider>,
    );
    expect(screen.getByRole("button", { name: /^Source 2: / })).toBeVisible();
    expect(screen.queryByText(/\[2\]/)).toBeNull();
  });
});
