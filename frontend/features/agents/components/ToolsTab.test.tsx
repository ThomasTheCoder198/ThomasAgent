import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import type { Agent } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { fromAgent } from "../draft";
import { ToolsTab } from "./ToolsTab";

const agent: Agent = {
  id: "a1",
  name: "A",
  description: "",
  instructions: "",
  kbId: "kb",
  kbName: "KB",
  kbMissing: false,
  modelOverrides: {},
  createdAt: "",
  updatedAt: "",
};

function renderTab(stored: Agent) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolsTab orgId="o1" agent={stored} draft={fromAgent(stored)} update={() => undefined} errors={{}} />
    </NextIntlClientProvider>,
  );
}

describe("ToolsTab", () => {
  it("lists the four KB tools while the KB exists", () => {
    renderTab(agent);
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
  });

  it("lists no tool for an Agent whose KB is gone, and says why (R8)", () => {
    renderTab({ ...agent, kbMissing: true });
    expect(screen.queryAllByRole("listitem")).toHaveLength(0);
    expect(screen.getByText("These tools return once you pick a Knowledge Base.")).toBeInTheDocument();
  });
});
