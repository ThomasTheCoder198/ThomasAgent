import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import messages from "@/messages/vi.json";

import { AgentMeta } from "./AgentMeta";

function renderMeta(kbMissing: boolean) {
  const { container } = render(
    <NextIntlClientProvider locale="vi" messages={messages}>
      <AgentMeta kbName="Chính sách" lines={["kb"]} toolCount={4} kbMissing={kbMissing} />
    </NextIntlClientProvider>,
  );
  return container;
}

describe("AgentMeta", () => {
  it("advertises the KB tools while the KB exists", () => {
    const container = renderMeta(false);
    expect(screen.getByText("4 công cụ")).toBeInTheDocument();
    expect(container.querySelectorAll(".rounded-full").length).toBeGreaterThan(1);
  });

  it("advertises no tool for an Agent whose KB is gone, since it runs without them (R8)", () => {
    const container = renderMeta(true);
    expect(screen.getByText("0 công cụ")).toBeInTheDocument();
    expect(screen.queryByText("4 công cụ")).toBeNull();
    // Only the destructive badge's own dot remains; the tool-source dots are gone.
    expect(container.querySelectorAll("[aria-hidden].rounded-full.size-2").length).toBe(0);
  });

  it("shows a fallback when the KB name is unavailable", () => {
    render(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <AgentMeta kbName="" lines={["kb"]} toolCount={4} kbMissing={false} />
      </NextIntlClientProvider>,
    );

    expect(screen.getByText(messages.agents.kbNameUnavailable)).toHaveAttribute(
      "title",
      messages.agents.kbNameUnavailableTitle,
    );
    expect(screen.getByText(/4 công cụ/)).toBeInTheDocument();
  });
});
