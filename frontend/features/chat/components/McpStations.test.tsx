import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { toRunView } from "../run-view";
import type { ChatMessage } from "../contract";
import { RunLine } from "./RunLine";

vi.mock("@/components/Orb", () => ({
  Orb: ({ state, color }: { state: string; color: string }) => (
    <span data-testid="orb" data-state={state} data-color={color} />
  ),
}));

it("maps core's composio line to the orange connecting station", () => {
  const view = toRunView({
    id: "c",
    role: "assistant",
    parts: [
      {
        type: "dynamic-tool",
        toolCallId: "c1",
        toolName: "COMPOSIO_SEARCH_TOOLS",
        state: "input-available",
        input: {},
        toolMetadata: { line: "composio", source: "Composio" },
      },
    ],
  });
  const { container } = render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <RunLine stations={view.stations} liveId="c1" onDecide={() => undefined} />
    </NextIntlClientProvider>,
  );
  expect(container.querySelector(".border-cmp")).toBeInTheDocument();
  expect(screen.getByTestId("orb")).toHaveAttribute("data-state", "connecting");
  expect(screen.getByTestId("orb")).toHaveAttribute("data-color", "#d96f00");
  expect(screen.getByText("Composio")).toBeVisible();
});

it("draws a live MCP station in blue with a connecting orb and renders core labels verbatim", () => {
  const message: ChatMessage = {
    id: "m",
    role: "assistant",
    parts: [
      {
        type: "dynamic-tool",
        toolCallId: "t",
        toolName: "mcp_notes_get_time",
        state: "input-available",
        input: {},
        toolMetadata: { line: "mcp", source: "Notes" },
      },
      { type: "data-status", data: { key: "mcp_unavailable", label: "Máy chủ Notes MCP không khả dụng." } },
      { type: "data-status", data: { key: "composio_unavailable", label: "Composio Notes is unavailable." } },
      { type: "data-status", data: { key: "thinking", label: "mcp_unavailable" } },
    ],
  };
  const view = toRunView(message);
  const { container } = render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <RunLine stations={view.stations} liveId="t" onDecide={() => undefined} />
    </NextIntlClientProvider>,
  );
  expect(container.querySelector(".border-mcp")).toBeInTheDocument();
  expect(screen.getByTestId("orb")).toHaveAttribute("data-state", "connecting");
  expect(screen.getByTestId("orb")).toHaveAttribute("data-color", "#0072ce");
  expect(screen.getByText("Máy chủ Notes MCP không khả dụng.")).toBeVisible();
  expect(screen.getByText("Composio Notes is unavailable.")).toBeVisible();
  expect(screen.getByText("mcp_unavailable")).toBeVisible();
});
