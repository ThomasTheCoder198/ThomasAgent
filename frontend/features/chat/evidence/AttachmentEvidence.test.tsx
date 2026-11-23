import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { citedSource } from "../citation-source";
import { CitationPassage } from "../components/CitationPassage";
import { ChatOrgContext } from "../ChatOrgContext";
import type { Citation } from "../run-view";
import { EvidencePanel } from "./EvidencePanel";

const loadPreview = vi.hoisted(() => vi.fn());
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

describe("attachment citations", () => {
  it("open a passage-only view: file, page and the quoted passage, never a KB preview or a download", () => {
    panel(attachmentCitation("Bên B thanh toán trong 30 ngày."));
    expect(screen.getAllByText("Attachment").length).toBeGreaterThan(0);
    expect(screen.getAllByText("contract.pdf").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Page 2").length).toBeGreaterThan(0);
    expect(screen.getByText("Bên B thanh toán trong 30 ngày.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /download/i })).toBeNull();
    expect(screen.queryByRole("link", { name: /download/i })).toBeNull();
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
