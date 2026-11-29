import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { PreviewTarget } from "@/features/attachments/preview";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";

import { AttachmentDocument } from "./AttachmentDocument";

const getAttachmentContent = vi.hoisted(() => vi.fn());
vi.mock("@/features/attachments/api", () => ({
  getAttachmentContent: (...a: unknown[]) => getAttachmentContent(...a),
  attachmentImageUrl: (t: { orgId: string; conversationId: string }, id: string) =>
    `/api/v1/orgs/${t.orgId}/conversations/${t.conversationId}/attachments/${id}/image`,
}));

const sent = (name: string): PreviewTarget => ({
  source: "sent",
  id: "a1",
  conversationId: "c1",
  name,
  mediaType: null,
  sizeBytes: null,
  pageCount: null,
});

function show(target: PreviewTarget, extra: { passages?: string[] } = {}) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <AttachmentDocument orgId="o1" target={target} {...extra} />
    </NextIntlClientProvider>,
  );
}
const content = (markdown: string | null, truncated = false) =>
  getAttachmentContent.mockResolvedValue({ mode: "inline", markdown, pageCount: 1, truncated });

beforeEach(() => {
  getAttachmentContent.mockReset();
});

describe("AttachmentDocument", () => {
  it("renders each sheet's label and its table", async () => {
    content(
      "[sheet Giá]\n\n| Item | Qty |\n| --- | --- |\n| Pen | 120 |\n\n[sheet Tổng]\n\n| Q | R |\n| --- | --- |\n| Q1 | 5 |",
    );
    show(sent("prices.xlsx"));
    expect(await screen.findByText("Sheet Giá")).toBeInTheDocument();
    expect(screen.getByText("Sheet Tổng")).toBeInTheDocument();
    expect(screen.getAllByRole("table")).toHaveLength(2);
    expect(screen.getByRole("columnheader", { name: "Item" })).toBeInTheDocument();
  });

  it("renders a Markdown document with headings, lists and a quiet page label", async () => {
    content("[trang 1]\n\n# Hợp đồng\n\n- Một\n- Hai");
    show(sent("contract.docx"));
    expect(await screen.findByText("Hợp đồng")).toBeInTheDocument();
    expect(screen.getByText("Page 1")).toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(2);
  });

  it("keeps a txt file's whitespace in a preformatted block", async () => {
    content("dòng 1\n  thụt vào");
    const { container } = show(sent("notes.txt"));
    await screen.findByText(/thụt vào/);
    expect(container.querySelector("pre")?.textContent).toBe("dòng 1\n  thụt vào");
  });

  it("shows a picture from the image route at panel width, without asking for content", () => {
    show(sent("shot.png"));
    expect(screen.getByRole("img", { name: "shot.png" })).toHaveAttribute(
      "src",
      "/api/v1/orgs/o1/conversations/c1/attachments/a1/image",
    );
    expect(getAttachmentContent).not.toHaveBeenCalled();
  });

  it("says when there is no text, without an error tone", async () => {
    content(null);
    show(sent("big-large.pdf"));
    const note = await screen.findByText("Preview not available for this file");
    expect(note).not.toHaveClass("text-destructive");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("says when only the first part is shown", async () => {
    content("[trang 1]\n\nAlpha", true);
    show(sent("long.pdf"));
    expect(await screen.findByText("Showing the first part of the file")).toBeInTheDocument();
    expect(screen.getByText("Alpha")).toBeInTheDocument();
  });

  it("an expired or deleted file reads as expired", async () => {
    getAttachmentContent.mockImplementation(() =>
      Promise.reject(new ApiError(ErrorCode.ATTACHMENT_NOT_FOUND, "x", 404)),
    );
    show(sent("old.pdf"));
    expect(await screen.findByText("The file has expired")).toBeInTheDocument();
  });

  it("an unavailable core is a recoverable error with the request id and Retry", async () => {
    getAttachmentContent.mockRejectedValueOnce(
      new ApiError(ErrorCode.RAGX_UNAVAILABLE, "x", 503, undefined, "req_abc"),
    );
    content("Hello");
    show(sent("a.pdf"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Request ID req_abc");
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Hello")).toBeInTheDocument();
    expect(getAttachmentContent).toHaveBeenCalledTimes(2);
  });

  it("highlights the cited block and scrolls it into view", async () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    content("[trang 1]\n\nIntro\n\nBên vi phạm chịu phạt 8% giá trị hợp đồng.");
    const { container } = show(sent("c.pdf"), { passages: ["Bên vi phạm chịu phạt 8% giá trị hợp đồng."] });
    await screen.findByText(/chịu phạt/);
    expect(container.querySelectorAll('[data-hit="true"]')).toHaveLength(1);
    expect(scroll).toHaveBeenCalled();
  });

  it("reads a draft text file locally, with no request", async () => {
    show({ source: "local", file: new File(["xin chào"], "n.txt", { type: "text/plain" }) });
    expect(await screen.findByText("xin chào")).toBeInTheDocument();
    expect(getAttachmentContent).not.toHaveBeenCalled();
  });
});
