import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { citedSource } from "../citation-source";
import { CitationPassage } from "../components/CitationPassage";
import { ChatOrgContext } from "../ChatOrgContext";
import type { Citation } from "../run-view";
import { EvidencePanel } from "./EvidencePanel";

const loadPreview = vi.hoisted(() => vi.fn());
const getAttachmentContent = vi.hoisted(() => vi.fn());
vi.mock("@/features/attachments/api", () => ({
  getAttachmentContent: (...a: unknown[]) => getAttachmentContent(...a),
  attachmentImageUrl: () => "/img",
}));
vi.mock("./preview", () => ({ loadPreview }));

const attachmentCitation = (snippet?: string): Citation => ({
  n: 1,
  sourceId: "S1",
  title: "contract.pdf",
  fileName: "contract.pdf",
  locator: {
    attachmentId: "a1",
    fileId: "a1",
    kbId: "",
    fileName: "contract.pdf",
    kbName: "",
    section: [],
    pageStart: 2,
    pageEnd: 2,
    blockIds: [],
    score: 1,
    snippet,
    locators: [],
  },
});

function panel(citation: Citation, attachmentStatus?: (id: string) => "expired" | "unknown") {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <EvidencePanel
        orgId="o1"
        conversationId="c1"
        open
        tab="evidence"
        onTab={vi.fn()}
        onClose={vi.fn()}
        citations={[citation]}
        cited={[1]}
        selected={1}
        onSelect={vi.fn()}
        stations={[]}
        usage={undefined}
        runId={undefined}
        live={false}
        attachmentStatus={attachmentStatus}
      />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  getAttachmentContent.mockReset();
  getAttachmentContent.mockResolvedValue({
    mode: "inline",
    markdown: ["[trang 1]", "Mở đầu", "[trang 2]", "Bên B thanh toán trong 30 ngày.", "Kết thúc"].join(
      "\n\n",
    ),
    pageCount: 2,
    truncated: false,
  });
});

describe("attachment citations", () => {
  it("shows the whole document with the cited passage highlighted, never a KB preview or a download", async () => {
    panel(attachmentCitation("Bên B thanh toán trong 30 ngày."));
    expect(await screen.findByText("Mở đầu")).toBeInTheDocument();
    expect(document.querySelectorAll('[data-hit="true"]')).toHaveLength(1);
    expect(document.querySelector('[data-hit="true"]')).toHaveTextContent("Bên B thanh toán trong 30 ngày.");
    expect(screen.getAllByText("Attachment").length).toBeGreaterThan(0);
    expect(screen.getAllByText("contract.pdf").length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: /download/i })).toBeNull();
    expect(loadPreview).not.toHaveBeenCalled();
  });

  it("keeps the passage-only view above the document when no block holds the passage", async () => {
    panel(attachmentCitation("Một câu không có trong tệp."));
    expect(await screen.findByText("Mở đầu")).toBeInTheDocument();
    expect(screen.getByText("Một câu không có trong tệp.")).toBeInTheDocument();
  });

  it("falls back to the passage when the file cannot be read", async () => {
    getAttachmentContent.mockRejectedValue(new Error("down"));
    panel(attachmentCitation("Bên B thanh toán trong 30 ngày."));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByText("Bên B thanh toán trong 30 ngày.")).toBeInTheDocument();
  });

  it("open a passage-only view: file, page and the quoted passage, never a KB preview or a download", () => {
    panel(attachmentCitation("Bên B thanh toán trong 30 ngày."), () => "expired");
    expect(screen.getAllByText("Attachment").length).toBeGreaterThan(0);
    expect(screen.getAllByText("contract.pdf").length).toBeGreaterThan(0);
    expect(screen.getByText("Bên B thanh toán trong 30 ngày.")).toBeInTheDocument();
    expect(getAttachmentContent).not.toHaveBeenCalled();
    expect(loadPreview).not.toHaveBeenCalled();
  });

  it("an expired file still shows its passage, with a one-line note", () => {
    panel(attachmentCitation("Điều 5."), () => "expired");
    expect(screen.getByText("Điều 5.")).toBeInTheDocument();
    expect(screen.getByText("The file has expired")).toBeInTheDocument();
  });

  it("without stored text the card says so instead of fetching a KB preview", () => {
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <ChatOrgContext value="o1">
          <CitationPassage source={citedSource(attachmentCitation())} />
        </ChatOrgContext>
      </NextIntlClientProvider>,
    );
    expect(screen.getByText("No passage is available for this source.")).toBeInTheDocument();
    expect(loadPreview).not.toHaveBeenCalled();
  });
});
