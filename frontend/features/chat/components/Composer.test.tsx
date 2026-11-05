import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { Composer } from "./Composer";

function renderComposer(overrides: Partial<React.ComponentProps<typeof Composer>> = {}) {
  const props = {
    busy: false,
    onSend: vi.fn(),
    onStop: vi.fn(),
    onSteer: vi.fn(),
    canSteer: false,
    models: [],
    providerNames: {},
    hasModels: false,
    modelId: undefined,
    onModelChange: vi.fn(),
    scope: null,
    contextRatio: 0,
    ...overrides,
  };
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Composer {...props} />
    </NextIntlClientProvider>,
  );
  return props;
}

describe("Composer", () => {
  it("shows tool-load failures inline with the request id without blocking chat", async () => {
    const { onSend } = renderComposer({
      toolCount: { title: "The MCP server's address is not allowed.", requestId: "req_blocked" },
    });
    expect(screen.getByRole("status")).toHaveTextContent(
      "Tools unavailable: The MCP server's address is not allowed.",
    );
    expect(screen.getByRole("status")).toHaveTextContent("req_blocked");
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "hello{Enter}");
    expect(onSend).toHaveBeenCalledExactlyOnceWith("hello");
  });
  it("sends the trimmed text on Enter and clears the field", async () => {
    const { onSend } = renderComposer();
    const field = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(field, "  hello  {Enter}");
    expect(onSend).toHaveBeenCalledExactlyOnceWith("hello");
    expect(field).toHaveValue("");
  });

  it("keeps Shift+Enter for a new line", async () => {
    const { onSend } = renderComposer();
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "a{Shift>}{Enter}{/Shift}b");
    expect(onSend).not.toHaveBeenCalled();
  });

  it("never sends half-composed IME text", () => {
    const { onSend } = renderComposer();
    const field = screen.getByRole("textbox", { name: "Message" });
    fireEvent.change(field, { target: { value: "xin chao" } });
    fireEvent.keyDown(field, { key: "Enter", isComposing: true });
    expect(onSend).not.toHaveBeenCalled();
  });

  it("disables send until there is text", async () => {
    renderComposer();
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "hi");
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled();
  });

  it("swaps send for stop while the agent runs", async () => {
    const { onStop } = renderComposer({ busy: true });
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(onStop).toHaveBeenCalledOnce();
  });

  it("offers Stop beside Send while parked without enabling Steer", async () => {
    const { onStop } = renderComposer({ approvalPending: true });
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(onStop).toHaveBeenCalledOnce();
    expect(screen.getByRole("button", { name: "Send" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: messages.chat.steer })).toBeNull();
  });

  it("waits for an explicit model when the org has no default", async () => {
    const { onSend } = renderComposer({
      hasModels: true,
      models: [
        {
          id: "m1",
          providerId: "p1",
          modelRef: "one",
          displayName: "One",
          capabilities: ["chat"],
          contextWindow: 1,
          source: "manual",
        },
      ],
    });
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "Xin chào");
    expect(screen.getByRole("button", { name: /send/i })).toBeDisabled();
    expect(screen.getByText("Choose a model to send")).toBeInTheDocument();
    expect(onSend).not.toHaveBeenCalled();
  });

  it("steers the running run on Enter while busy", async () => {
    const { onSteer, onSend } = renderComposer({ busy: true, canSteer: true });
    const field = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(field, "only the price table{Enter}");
    expect(onSteer).toHaveBeenCalledExactlyOnceWith("only the price table");
    expect(onSend).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: messages.chat.stop })).toBeVisible();
  });

  it("steer is disabled until the run id streams", async () => {
    const { onSteer } = renderComposer({ busy: true, canSteer: false });
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "too early{Enter}");
    expect(onSteer).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: messages.chat.steer })).toBeDisabled();
  });

  it("refuses a message longer than core accepts", () => {
    const { onSend } = renderComposer();
    fireEvent.change(screen.getByRole("textbox", { name: "Message" }), {
      target: { value: "x".repeat(8001) },
    });
    expect(screen.getByRole("button", { name: messages.chat.send })).toBeDisabled();
    expect(screen.getByText(messages.chat.tooLong)).toBeVisible();
    expect(onSend).not.toHaveBeenCalled();
  });

  it("holds a steer to its own, shorter cap", () => {
    const { onSteer } = renderComposer({ busy: true, canSteer: true });
    fireEvent.change(screen.getByRole("textbox", { name: "Message" }), {
      target: { value: "x".repeat(2001) },
    });
    expect(screen.getByRole("button", { name: messages.chat.steer })).toBeDisabled();
    expect(onSteer).not.toHaveBeenCalled();
  });

  it("hides the context meter until a run has measured something", () => {
    renderComposer({ contextRatio: 0 });
    expect(screen.queryByRole("meter")).toBeNull();
  });

  it("counts the tools the Agent really has", () => {
    renderComposer({
      toolCount: 4,
      scope: {
        agent: { id: "a", name: "A" },
        kb: { id: "k", name: "KB", missing: false },
        toolSources: [{ line: "kb", name: "KB" }],
      },
    });
    expect(screen.getByText("4 tools")).toBeInTheDocument();
  });

  it("shows the authoritative total including App tools", () => {
    renderComposer({
      toolCount: 6,
      scope: {
        agent: { id: "a", name: "A" },
        kb: { id: "k", name: "KB", missing: false },
        toolSources: [{ line: "kb", name: "KB" }],
      },
    });
    expect(screen.getByText("6 tools")).toBeInTheDocument();
    expect(screen.queryByText("4 tools")).toBeNull();
  });

  it("shows no tools when the Agent's KB was deleted", () => {
    renderComposer({
      toolCount: 0,
      scope: {
        agent: { id: "a", name: "A" },
        kb: { id: "k", name: "KB", missing: true },
        toolSources: [{ line: "kb", name: "KB" }],
      },
    });
    expect(screen.getByText("0 tools")).toBeInTheDocument();
  });

  it("shows a localized fallback when core cannot load the KB name", () => {
    renderComposer({
      scope: {
        agent: { id: "a", name: "A" },
        kb: { id: "k", name: "", missing: false },
        toolSources: [{ line: "kb", name: "" }],
      },
    });

    const label = screen.getByText(messages.chat.kbNameUnavailable);
    expect(label.closest("[title]")).toHaveAttribute("title", messages.chat.kbNameUnavailableTitle);
  });

  it("keeps the deleted KB label when its name is unavailable", () => {
    renderComposer({
      scope: {
        agent: { id: "a", name: "A" },
        kb: { id: "k", name: "", missing: true },
        toolSources: [],
      },
    });

    expect(screen.getByText(messages.chat.kbDeletedShort).closest("[title]")).toHaveAttribute(
      "title",
      messages.chat.kbDeletedShort,
    );
  });

  it("ties the too-long message to the field for assistive tech", () => {
    renderComposer();
    const field = screen.getByRole("textbox", { name: "Message" });
    fireEvent.change(field, { target: { value: "x".repeat(8001) } });
    expect(field).toBeInvalid();
    expect(field).toHaveAccessibleDescription(messages.chat.tooLong);
  });

  it("says a new message cancels the pending approval, and stays open for it", async () => {
    const { onSend } = renderComposer({ approvalPending: true });
    const field = screen.getByRole("textbox", { name: "Message" });
    const hint = screen.getByText("Sending a new message cancels the pending approval.");
    expect(field).toHaveAccessibleDescription(hint.textContent ?? "");
    expect(field).toBeEnabled();
    await userEvent.type(field, "Never mind{Enter}");
    expect(onSend).toHaveBeenCalledExactlyOnceWith("Never mind");
  });

  it("has no approval hint when nothing is pending", () => {
    renderComposer();
    expect(screen.queryByText(/cancels the pending approval/)).toBeNull();
  });
});
