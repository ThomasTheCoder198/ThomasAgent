import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import type { ChatMessage } from "../contract";
import { AssistantMessage } from "./AssistantMessage";
import { HeroSources } from "./ChatHero";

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
