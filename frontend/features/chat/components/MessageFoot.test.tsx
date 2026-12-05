import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";

import type { RunUsage } from "../contract";
import { MessageFoot } from "./MessageFoot";

vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));

const usage: RunUsage = {
  runId: "R-0001",
  inputTokens: 1200,
  outputTokens: 300,
  costUsd: 0.0061,
  ttftMs: 800,
  durationMs: 4000,
  contextWindow: 128000,
};

function show(value: RunUsage | undefined) {
  render(
    <NextIntlClientProvider locale="en" messages={en}>
      <MessageFoot text="answer" usage={value} onInspect={vi.fn()} />
    </NextIntlClientProvider>,
  );
}

describe("MessageFoot", () => {
  it("shows the run's cost", () => {
    show(usage);
    expect(screen.getByText("$0.0061")).toBeVisible();
  });

  it("shows unpriced: an absent cost reads as unknown, never as $0.00", () => {
    show({ ...usage, costUsd: null });
    expect(screen.getByText(en.common.costUnknown)).toBeVisible();
    expect(screen.queryByText(/\$0\.00/)).toBeNull();
  });

  it("says nothing of cost when core withheld the key (a member without usage.read)", () => {
    const bare: Partial<typeof usage> = { ...usage };
    delete bare.costUsd;
    show(bare as typeof usage);
    expect(screen.queryByText(en.common.costUnknown)).toBeNull();
    expect(screen.queryByText(/\$/)).toBeNull();
    expect(screen.getByText(usage.runId)).toBeVisible();
  });

  it("keeps a priced zero as a real zero", () => {
    show({ ...usage, costUsd: 0 });
    expect(screen.getByText("$0.00")).toBeVisible();
  });
});
