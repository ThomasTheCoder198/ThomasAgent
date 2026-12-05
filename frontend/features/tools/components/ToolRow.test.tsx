import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ApiError } from "@/lib/api/client";
import type { AppTool } from "@/lib/core/types";
import { ToolRow } from "./ToolRow";
const { notifyError } = vi.hoisted(() => ({ notifyError: vi.fn() }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: notifyError }) }));
const tool: AppTool = {
  id: "t1",
  name: "note",
  modelName: "app_sample_note",
  description: "Note",
  policy: "ask",
  public: false,
  manifestPublic: false,
  readOnly: false,
  idempotent: false,
  timeoutMs: 1000,
  failureMode: "skip",
  inActiveVersion: true,
};
const policy = (name: string) => screen.getByRole("radio", { name });
const open = () => userEvent.click(screen.getByRole("button", { name: /Details/ }));
function show(patch: Partial<AppTool> = {}, update = vi.fn()) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolRow orgId="o1" tool={{ ...tool, ...patch }} update={update} />
    </NextIntlClientProvider>,
  );
}
describe("ToolRow", () => {
  it("disables policy changes while the immediate save is pending", async () => {
    let complete!: (value: AppTool) => void;
    const update = vi.fn(
      () =>
        new Promise<AppTool>((resolve) => {
          complete = resolve;
        }),
    );
    show({}, update);
    await userEvent.click(policy("Automatic"));
    expect(policy("Automatic")).toBeChecked();
    expect(policy("Off")).toBeDisabled();
    expect(screen.getByRole("listitem")).toHaveAttribute("aria-busy", "true");
    complete({ ...tool, policy: "auto" });
    await waitFor(() => expect(policy("Off")).toBeEnabled());
  });
  it.each(["mcp", "composio"] as const)("hides App-only execution facts for %s", async (source) => {
    show({ source });
    await open();
    expect(screen.queryByText("Timeout")).not.toBeInTheDocument();
    expect(screen.queryByText("Failure mode")).not.toBeInTheDocument();
    expect(screen.getByText("Read-only")).toBeVisible();
  });
  it("retains execution facts for Apps", async () => {
    show();
    await open();
    expect(screen.getByText("Timeout")).toBeVisible();
    expect(screen.getByText("Failure mode")).toBeVisible();
  });
  it("uses MCP missing independently of App version membership", () => {
    show({ source: "mcp", missing: true, inActiveVersion: true });
    expect(screen.getByText("Missing from the server's latest tools")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Ask first" })).toBeDisabled();
  });
  it("keeps a current MCP definition editable without an App version", () => {
    show({ source: "mcp", missing: false, inActiveVersion: false });
    expect(screen.getByRole("radio", { name: "Ask first" })).toBeEnabled();
  });
  it("reviews a changed MCP tool without changing its policy", async () => {
    const update = vi.fn().mockResolvedValue({ ...tool, source: "mcp", needsReview: false });
    show({ source: "mcp", needsReview: true }, update);
    expect(screen.getByText("Needs review")).toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Review/ }));
    expect(update).toHaveBeenCalledWith({ reviewed: true });
    await waitFor(() => expect(screen.queryByText("Needs review")).not.toBeInTheDocument());
    expect(screen.queryByText("Needs review")).not.toBeInTheDocument();
  });
  it("disables public when the manifest does not allow it", async () => {
    show();
    await open();
    expect(screen.getByRole("switch", { name: /Public \(widget\)/ })).toBeDisabled();
    expect(screen.getByText("The app's manifest does not allow public use.")).toBeInTheDocument();
  });
  it("rolls back a rejected policy change and reports it", async () => {
    const update = vi.fn().mockRejectedValue(new ApiError("TOOL_NOT_FOUND", "x", 404));
    show({}, update);
    await userEvent.click(policy("Off"));
    expect(update).toHaveBeenCalledWith({ policy: "off" });
    await waitFor(() => expect(policy("Ask first")).toBeChecked());
    expect(notifyError).toHaveBeenCalledWith(expect.objectContaining({ code: "TOOL_NOT_FOUND" }));
  });
  it("saves a policy at once with one tap and ignores a tap on the selected one", async () => {
    const update = vi.fn().mockResolvedValue({ ...tool, policy: "auto" });
    show({}, update);
    await userEvent.click(policy("Automatic"));
    await waitFor(() => expect(policy("Automatic")).toBeChecked());
    await userEvent.click(policy("Automatic"));
    expect(update).toHaveBeenCalledTimes(1);
    expect(update).toHaveBeenCalledWith({ policy: "auto" });
  });
  it("clamps the description to one line and shows the full text under Details", async () => {
    const long = "word ".repeat(60).trim();
    show({ description: long });
    expect(screen.getByTitle(long)).toHaveClass("truncate");
    const toggle = screen.getByRole("button", { name: /Details/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(toggle);
    expect(screen.getByRole("button", { name: /Collapse/ })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getAllByText(long)).toHaveLength(2);
  });
  it("shows the field error beside the row when core rejects public from a stale page", async () => {
    const update = vi
      .fn()
      .mockRejectedValue(
        new ApiError(
          "VALIDATION_FAILED",
          "Invalid",
          400,
          { fields: [{ field: "public", code: "NOT_PUBLIC_IN_MANIFEST" }] },
          "req_12345678",
        ),
      );
    show({ manifestPublic: true }, update);
    await open();
    await userEvent.click(screen.getByRole("switch", { name: /Public \(widget\)/ }));
    expect(update).toHaveBeenCalledWith({ public: true });
    expect(await screen.findByText("public")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("The app's manifest does not allow public use.");
    expect(screen.getByRole("switch", { name: /Public \(widget\)/ })).not.toBeChecked();
    expect(notifyError).toHaveBeenCalledWith(expect.objectContaining({ code: "VALIDATION_FAILED" }));
  });
  it("disables retained tools missing from the active version", () => {
    show({ inActiveVersion: false });
    expect(screen.getByText("Not in the active version")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Ask first" })).toBeDisabled();
  });
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
