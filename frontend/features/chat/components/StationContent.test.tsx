import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import messages from "@/messages/en.json";
import viMessages from "@/messages/vi.json";
import { errorDefinitions } from "@/lib/errors/codes.gen";

import type { ToolStation } from "../run-view";
import { ToolBody, ToolLabel } from "./StationContent";

const base: ToolStation = {
  kind: "tool",
  id: "k1",
  name: "kb_search",
  title: "kb_search",
  line: "kb",
  source: "Chính sách",
  state: "done",
  input: { query: "hoàn tiền" },
  ownerApproved: false,
};

const result = (source: number, fileName: string) => ({
  source,
  chunkId: `c${source}`,
  fileId: `f-${fileName}`,
  fileName,
  fileVersion: 1,
  nodeId: "n",
  section: [],
  pageStart: 1,
  pageEnd: 1,
  score: 0.8,
  blocks: [],
});

const wrap = (node: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {node}
    </NextIntlClientProvider>,
  );

describe("KB stations", () => {
  it("summarises kb_search results by passages and files", () => {
    wrap(
      <ToolBody
        station={{
          ...base,
          output: {
            results: [result(1, "a.pdf"), result(2, "a.pdf"), result(3, "b.docx")],
            insufficientEvidence: false,
          },
        }}
      />,
    );
    expect(screen.getByText("3 passages from 2 documents")).toBeVisible();
    expect(screen.getByTitle("b.docx")).toBeVisible();
  });

  it("says when the KB had no good evidence", () => {
    wrap(<ToolBody station={{ ...base, output: { results: [], insufficientEvidence: true } }} />);
    expect(screen.getByText(messages.chat.noEvidence)).toBeVisible();
  });

  it("labels a section read by its title and file", () => {
    wrap(
      <ToolLabel
        station={{
          ...base,
          name: "kb_read_section",
          input: { nodeId: "n" },
          output: {
            title: "§2.1 Hoàn tiền",
            fileName: "a.pdf",
            nodeId: "n",
            fileId: "f",
            path: [],
            blocks: [],
            truncated: false,
          },
        }}
      />,
    );
    expect(screen.getByText("§2.1 Hoàn tiền")).toBeVisible();
  });

  it("labels a document list by its count", () => {
    wrap(<ToolLabel station={{ ...base, name: "kb_list_documents", input: {}, output: [{}, {}] }} />);
    expect(screen.getByText(/Listed 2 documents in/)).toBeVisible();
  });

  it("shows a failed tool's catalog message, not the raw code", () => {
    wrap(<ToolBody station={{ ...base, state: "error", errorText: "RAGX_UNAVAILABLE" }} />);
    expect(screen.getByText("The document service is unavailable. Please try again.")).toBeVisible();
  });

  it("falls back to a plain sentence for an error text that is not a catalog code", () => {
    wrap(<ToolBody station={{ ...base, state: "error", errorText: "boom" }} />);
    expect(screen.getByText(messages.chat.toolFailed)).toBeVisible();
  });
});

describe("KB station robustness", () => {
  it("does not crash on a kb_search output of a shape it does not know", () => {
    wrap(<ToolBody station={{ ...base, output: { chunks: 8, documents: ["a.pdf"] } }} />);
    expect(screen.getByText("“hoàn tiền”")).toBeVisible();
  });
});

describe("source-aware station failures", () => {
  for (const locale of ["en", "vi"] as const) {
    for (const source of ["Composio", "composio", "Notes MCP"]) {
      it(`${locale}: names ${source} for MCP_TOOL_FAILED`, () => {
        render(
          <NextIntlClientProvider locale={locale} messages={locale === "vi" ? viMessages : messages}>
            <ToolBody
              station={{
                ...base,
                source,
                line: source === "Notes MCP" ? "mcp" : "cmp",
                state: "error",
                errorText: "MCP_TOOL_FAILED",
              }}
            />
          </NextIntlClientProvider>,
        );
        expect(
          screen.getByText(
            source === "Notes MCP"
              ? errorDefinitions.MCP_TOOL_FAILED.message[locale]
              : locale === "vi"
                ? "Công cụ Composio báo lỗi."
                : "The Composio tool reported an error.",
          ),
        ).toBeVisible();
      });
    }
  }
  it("preserves other catalog errors for Composio", () => {
    wrap(
      <ToolBody
        station={{
          ...base,
          source: "Composio",
          line: "cmp",
          state: "error",
          errorText: "COMPOSIO_UNAVAILABLE",
        }}
      />,
    );
    expect(screen.getByText(errorDefinitions.COMPOSIO_UNAVAILABLE.message.en)).toBeVisible();
  });
});
