import { render, screen } from "@testing-library/react";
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

  it("rings flagged roundels and counts them under the answer", () => {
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
    expect(screen.getByRole("button", { name: /Source 1\. .*may not match/ })).toBeVisible();
    expect(screen.getByText(/1 citation may not match/)).toBeVisible();
  });

  it("draws an unflagged roundel plainly and says nothing about flags", () => {
    renderIntl(<AssistantMessage message={cited()} streaming={false} {...handlers} />);
    expect(screen.getByRole("button", { name: "Source 1" })).toBeVisible();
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

describe("HeroSources", () => {
  it("names every source the agent can reach", () => {
    renderIntl(<HeroSources />);
    const list = screen.getByRole("list", { name: "Tool sources" });
    expect(list).toHaveTextContent(/Model.*KB.*MCP.*Composio.*Apps/);
  });
});
