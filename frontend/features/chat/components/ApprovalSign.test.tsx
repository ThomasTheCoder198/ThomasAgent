import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";
import viMessages from "@/messages/vi.json";

import type { ToolStation } from "../run-view";
import { ApprovalSign } from "./ApprovalSign";

const station: ToolStation = {
  kind: "tool",
  id: "t1",
  name: "composio_send_mail",
  title: "Send mail",
  line: "cmp",
  source: "Gmail",
  state: "awaiting",
  input: { to: "a@b.vn", cc: ["c@d.vn", "e@f.vn"] },
  approvalId: "ap-1",
  ownerApproved: false,
};

function renderSign(onDecide = vi.fn(), disabled = false) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ApprovalSign station={station} onDecide={onDecide} disabled={disabled} />
    </NextIntlClientProvider>,
  );
  return onDecide;
}

const closed = (closedReason: NonNullable<ToolStation["closedReason"]>): ToolStation => ({
  ...station,
  state: closedReason === "interrupted" ? "error" : "denied",
  approvalId: undefined,
  closedReason,
});

describe("ApprovalSign", () => {
  it("wears the tool's own line colour, not a fixed one", () => {
    renderSign();
    const card = screen.getByRole("region", { name: "Needs your approval" });
    expect(card.querySelector(".bg-cmp")).not.toBeNull();
    expect(card.querySelector(".bg-mcp, .bg-mcp-tint")).toBeNull();
    expect(card).not.toHaveClass("bg-mcp-tint");
  });

  it("lists the real arguments", () => {
    renderSign();
    expect(screen.getByText("a@b.vn")).toBeInTheDocument();
    expect(screen.getByText("c@d.vn, e@f.vn")).toBeInTheDocument();
  });

  it("answers allow, deny and always allow with the approval id", async () => {
    // One sign takes one answer (see the lock test below), so each answer gets its own sign.
    const onDecide = vi.fn();
    for (const name of ["Allow", "Deny", "Always allow"]) {
      const { unmount } = render(
        <NextIntlClientProvider locale="en" messages={messages}>
          <ApprovalSign station={station} onDecide={onDecide} />
        </NextIntlClientProvider>,
      );
      await userEvent.click(screen.getByRole("button", { name }));
      unmount();
    }
    expect(onDecide.mock.calls).toEqual([
      [{ approvalId: "ap-1", approved: true, always: false }],
      [{ approvalId: "ap-1", approved: false, always: false }],
      [{ approvalId: "ap-1", approved: true, always: true }],
    ]);
  });

  it("locks the answers while the run is still streaming", () => {
    renderSign(vi.fn(), true);
    expect(screen.getByRole("button", { name: "Allow" })).toBeDisabled();
  });

  it("locks all three answers after one click until the stream answers, so a decision is never sent twice", async () => {
    const onDecide = renderSign();
    await userEvent.click(screen.getByRole("button", { name: "Allow" }));
    for (const name of ["Allow", "Deny", "Always allow"])
      expect(screen.getByRole("button", { name })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Deny" }));
    expect(onDecide).toHaveBeenCalledTimes(1);
  });

  it("explains in text that always allow reaches the whole organisation", () => {
    renderSign();
    const hint = screen.getByText("Applies to the whole organisation: this tool will not ask again.");
    expect(screen.getByRole("button", { name: "Always allow" })).toHaveAccessibleDescription(
      hint.textContent ?? "",
    );
  });

  it("says the same in Vietnamese, the default language", () => {
    render(
      <NextIntlClientProvider locale="vi" messages={viMessages}>
        <ApprovalSign station={station} onDecide={vi.fn()} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText("Áp dụng cho cả tổ chức: công cụ này sẽ không hỏi lại.")).toBeInTheDocument();
  });

  it.each([
    ["expired", "Expired"],
    ["stopped", "Stopped"],
    ["superseded", "Replaced by a new message"],
    ["denied", "Denied"],
    ["interrupted", "Interrupted"],
  ] as const)("a %s station shows %s and no buttons", (reason, label) => {
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ApprovalSign station={closed(reason)} onDecide={vi.fn()} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
    // The arguments stay readable: the record of what was asked is the point of keeping the card.
    expect(screen.getByText("a@b.vn")).toBeInTheDocument();
  });

  it.each([
    ["expired", "Đã hết hạn"],
    ["stopped", "Đã dừng"],
    ["superseded", "Đã thay bằng tin nhắn mới"],
    ["denied", "Đã từ chối"],
    ["interrupted", "Bị gián đoạn"],
  ] as const)("a %s station reads %s in Vietnamese", (reason, label) => {
    render(
      <NextIntlClientProvider locale="vi" messages={viMessages}>
        <ApprovalSign station={closed(reason)} onDecide={vi.fn()} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText(label)).toBeInTheDocument();
  });
});
