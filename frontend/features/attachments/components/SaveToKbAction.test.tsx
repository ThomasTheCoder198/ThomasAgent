import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { UserMessage } from "@/features/chat/components/AssistantMessage";
import { ChatOrgContext } from "@/features/chat/ChatOrgContext";
import type { ChatMessage } from "@/features/chat/contract";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";

import type { ChatAttachment } from "../contract";
import type { ConversationAttachments, SentAttachmentStatus } from "../useConversationAttachments";

vi.mock("@/components/Orb", () => ({ Orb: () => null }));
const notify = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), problem: vi.fn(), error: vi.fn() }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));
const saveAttachmentToKb = vi.fn();
vi.mock("../api", () => ({ saveAttachmentToKb: (...a: unknown[]) => saveAttachmentToKb(...a) }));

const record = (id: string, change: Partial<ChatAttachment> = {}): ChatAttachment => ({
  id,
  conversationId: "c1",
  name: `${id}.pdf`,
  mediaType: "application/pdf",
  sizeBytes: 2048,
  status: "ready",
  mode: "inline",
  pageCount: 3,
  errorCode: null,
  createdAt: "2026-11-22T00:00:00Z",
  expiresAt: "2026-12-22T00:00:00Z",
  ...change,
});

function known(statuses: Record<string, SentAttachmentStatus>): ConversationAttachments {
  return { statusOf: (id) => statuses[id] ?? "expired", remember: vi.fn(), count: 0 };
}

const message: ChatMessage = {
  id: "u1",
  role: "user",
  parts: [
    { type: "file", mediaType: "application/pdf", filename: "contract.pdf", url: "attachment:a1" },
    { type: "file", mediaType: "text/csv", filename: "prices.csv", url: "attachment:a2" },
    { type: "text", text: "Compare these" },
  ],
};

function renderMessage(attachments: ConversationAttachments, ui: ChatMessage = message) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ChatOrgContext value="o1">
        <UserMessage message={ui} attachments={attachments} />
      </ChatOrgContext>
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  saveAttachmentToKb.mockReset();
  Object.values(notify).forEach((m) => m.mockReset());
});

describe("UserMessage attachments", () => {
  it("shows a user message's files as chips, in the order sent, above the text", () => {
    renderMessage(
      known({
        a1: record("a1", { name: "contract.pdf" }),
        a2: record("a2", { name: "prices.csv", mode: "indexed" }),
      }),
    );
    const chips = screen.getAllByRole("button", { name: /, options$/ });
    expect(chips.map((c) => c.getAttribute("aria-label"))).toEqual([
      "contract.pdf, options",
      "prices.csv, options",
    ]);
    expect(chips[0]).toHaveTextContent("3 pages");
    expect(chips[1]).toHaveTextContent("Large file · searched when needed");
    const text = screen.getByText("Compare these");
    expect(chips[1]!.compareDocumentPosition(text) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("an expired attachment shows the expired label and no actions", () => {
    renderMessage(known({ a2: record("a2", { name: "prices.csv" }) }));
    expect(screen.getByText(/Expired/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "contract.pdf, options" })).toBeNull();
    expect(screen.getByRole("button", { name: "prices.csv, options" })).toBeInTheDocument();
  });

  it("a list that could not be read never claims expired", () => {
    renderMessage(known({ a1: "unknown", a2: "unknown" }));
    expect(screen.queryByText(/Expired/)).toBeNull();
    expect(screen.getAllByText(/Status unknown/)).toHaveLength(2);
  });

  it("Save to KB toasts the KB it landed in and disables itself while pending", async () => {
    let resolve!: (value: unknown) => void;
    saveAttachmentToKb.mockReturnValue(new Promise((r) => (resolve = r)));
    renderMessage(known({ a1: record("a1", { name: "contract.pdf" }), a2: record("a2") }));
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Save to Knowledge Base" }));
    expect(saveAttachmentToKb).toHaveBeenCalledWith({ orgId: "o1", conversationId: "c1" }, "a1", "en");
    expect(screen.getByRole("button", { name: "contract.pdf, options" })).toHaveTextContent("Saving to KB…");
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    expect(screen.getByRole("menuitem", { name: "Save to Knowledge Base" })).toHaveAttribute(
      "aria-disabled",
      "true",
    );
    await userEvent.keyboard("{Escape}");
    resolve({ fileId: "f1", kbId: "k1", kbName: "Hợp đồng", fileName: "contract.pdf", status: "pending" });
    await waitFor(() => expect(notify.success).toHaveBeenCalled());
    expect(notify.success.mock.calls[0]?.[0]).toBe("Saved contract.pdf to Hợp đồng");
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    expect(screen.getByRole("menuitem", { name: "Saved to KB" })).toHaveAttribute("aria-disabled", "true");
  });

  it("a file the KB already holds is an info toast", async () => {
    saveAttachmentToKb.mockResolvedValue({
      fileId: "f1",
      kbId: "k1",
      kbName: "Hợp đồng",
      fileName: "contract.pdf",
      status: "ready",
    });
    renderMessage(known({ a1: record("a1", { name: "contract.pdf" }), a2: record("a2") }));
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Save to Knowledge Base" }));
    await waitFor(() =>
      expect(notify.info).toHaveBeenCalledWith("contract.pdf is already in Hợp đồng", expect.anything()),
    );
  });

  it("a refused save shows the catalog error and the item comes back", async () => {
    const failure = new ApiError(ErrorCode.ATTACHMENT_NOT_FOUND, "x", 404);
    saveAttachmentToKb.mockRejectedValueOnce(failure);
    renderMessage(known({ a1: record("a1", { name: "contract.pdf" }), a2: record("a2") }));
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Save to Knowledge Base" }));
    await waitFor(() => expect(notify.error).toHaveBeenCalledWith(failure));
    await userEvent.click(screen.getByRole("button", { name: "contract.pdf, options" }));
    expect(screen.getByRole("menuitem", { name: "Save to Knowledge Base" })).not.toHaveAttribute(
      "aria-disabled",
    );
  });
});
