import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import type { Citation } from "../run-view";
import { PreviewView } from "./PreviewView";

const preview = {
  fileId: "f1",
  version: 1,
  provider: "local" as const,
  pageCount: 2,
  blocks: [
    {
      blockId: "h",
      nodeId: "n",
      type: "heading" as const,
      text: "Điều 2",
      locator: { kind: "text_lines" as const },
    },
    {
      blockId: "b1",
      nodeId: "n",
      type: "text" as const,
      text: "14 ngày",
      locator: { kind: "text_lines" as const },
    },
    {
      blockId: "b2",
      nodeId: "n",
      type: "table" as const,
      text: "a | b",
      locator: { kind: "text_lines" as const },
    },
  ],
};

const cite = (n: number, blockIds: string[]): Citation => ({
  n,
  sourceId: `S${n}`,
  title: "§2",
  fileName: "a.pdf",
  locator: {
    fileId: "f1",
    kbId: "k1",
    fileName: "a.pdf",
    kbName: "KB",
    section: ["Điều 2"],
    pageStart: 1,
    pageEnd: 1,
    blockIds,
    score: 0.9,
    locators: [],
  },
});

const wrap = (node: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {node}
    </NextIntlClientProvider>,
  );

describe("PreviewView", () => {
  it("highlights the selected citation's blocks and tags every citation of the file", () => {
    wrap(
      <PreviewView
        preview={preview}
        citations={[cite(1, ["b1"]), cite(2, ["b2"])]}
        selected={1}
        onSelect={vi.fn()}
      />,
    );
    expect(screen.getByText("14 ngày").closest("[data-hit]")).toHaveAttribute("data-hit", "true");
    expect(screen.getByText("a | b").closest("[data-hit]")).toHaveAttribute("data-hit", "false");
    expect(screen.getAllByRole("button", { name: /Source [12]/ })).toHaveLength(2);
  });

  it("says the document changed when no cited block is found", () => {
    wrap(<PreviewView preview={preview} citations={[cite(1, ["gone"])]} selected={1} onSelect={vi.fn()} />);
    expect(screen.getByText(messages.evidence.changed)).toBeVisible();
    expect(screen.getByText("14 ngày")).toBeVisible();
  });

  it("does not highlight a citation from another file version, even when its block ids still exist", () => {
    const cited = cite(1, ["b1"]);
    const old = { ...cited, locator: { ...cited.locator!, fileVersion: preview.version + 1 } };
    wrap(<PreviewView preview={preview} citations={[old]} selected={1} onSelect={vi.fn()} />);
    expect(screen.getByText(messages.evidence.changed)).toBeVisible();
    expect(screen.getByText("14 ngày").closest("[data-hit]")).toHaveAttribute("data-hit", "false");
    expect(screen.queryAllByRole("button", { name: /Source 1/ })).toHaveLength(0);
  });

  describe("block k of an [n.k] citation (R10)", () => {
    const all = cite(1, ["h", "b1", "b2"]);
    const hits = () =>
      ["Điều 2", "14 ngày", "a | b"].map((text) =>
        screen.getByText(text).closest("[data-hit]")?.getAttribute("data-hit"),
      );

    it("highlights only the k-th block, 1-based", () => {
      wrap(
        <PreviewView preview={preview} citations={[all]} selected={1} selectedBlock={2} onSelect={vi.fn()} />,
      );
      expect(hits()).toEqual(["false", "true", "false"]);
      expect(screen.getByText("14 ngày").closest("[data-hit]")).toHaveAttribute("aria-current", "true");
    });

    it("highlights every block of the source for a plain [n]", () => {
      wrap(<PreviewView preview={preview} citations={[all]} selected={1} onSelect={vi.fn()} />);
      expect(hits()).toEqual(["true", "true", "true"]);
    });

    it.each([0, 4, -1, 1.5, Number.NaN])("falls back to every block for k=%s", (k) => {
      wrap(
        <PreviewView preview={preview} citations={[all]} selected={1} selectedBlock={k} onSelect={vi.fn()} />,
      );
      expect(hits()).toEqual(["true", "true", "true"]);
    });
  });

  it("draws a Markdown block as a table with real cells and bold as bold, not as raw pipes and asterisks", () => {
    const md = {
      ...preview,
      blocks: [
        {
          blockId: "t",
          nodeId: "n",
          type: "table" as const,
          text: ["| Feature | Version |", "| --- | --- |", "| Legacy route | v3.0 |"].join("\n"),
          locator: { kind: "text_lines" as const },
        },
        {
          blockId: "p",
          nodeId: "n",
          type: "text" as const,
          text: "**Why deferred:** simpler",
          locator: { kind: "text_lines" as const },
        },
      ],
    };
    wrap(<PreviewView preview={md} citations={[]} selected={undefined} onSelect={vi.fn()} />);
    expect(screen.getByRole("columnheader", { name: "Feature" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "Legacy route" })).toBeInTheDocument();
    expect(screen.getByText("Why deferred:").tagName).toBe("STRONG");
    expect(screen.queryByText(/\|/)).toBeNull();
  });
});
