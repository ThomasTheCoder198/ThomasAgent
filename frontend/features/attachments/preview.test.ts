import { describe, expect, it } from "vitest";

import { blockIsCited, documentParts, isLocallyPreviewable, previewKind } from "./preview";

describe("previewKind", () => {
  it("tells pictures, plain text and extracted documents apart", () => {
    expect(previewKind("a.PNG")).toBe("image");
    expect(previewKind("a.txt")).toBe("text");
    expect(previewKind("a.xlsx")).toBe("document");
    expect(previewKind("a.csv")).toBe("document");
  });

  it("a draft csv is raw text (nothing extracted yet) but a draft md stays Markdown", () => {
    expect(previewKind("a.csv", "local")).toBe("text");
    expect(previewKind("a.md", "local")).toBe("document");
  });

  it("only pictures and text-like drafts preview before sending", () => {
    expect(["a.jpg", "a.txt", "a.md", "a.csv"].every(isLocallyPreviewable)).toBe(true);
    expect(["a.pdf", "a.docx", "a.xlsx", "a.pptx"].some(isLocallyPreviewable)).toBe(false);
  });
});

describe("documentParts", () => {
  it("splits at page and sheet markers and keeps a table as one block", () => {
    const parts = documentParts(
      "[sheet Giá]\n\n| a | b |\n| - | - |\n| 1 | 2 |\n\nghi chú\n\n[trang 2]\n\nHết",
    );
    expect(parts).toEqual([
      { type: "sheet", name: "Giá" },
      { type: "block", text: "| a | b |\n| - | - |\n| 1 | 2 |" },
      { type: "block", text: "ghi chú" },
      { type: "page", page: 2 },
      { type: "block", text: "Hết" },
    ]);
  });

  it("a text without markers is its blocks alone", () => {
    expect(documentParts("one\n\ntwo")).toHaveLength(2);
  });
});

describe("blockIsCited", () => {
  it("matches a passage through Markdown punctuation and case", () => {
    expect(blockIsCited("## Phạt vi phạm: **8%** giá trị", ["phạt vi phạm 8 giá trị"])).toBe(true);
  });

  it("matches a table block against its pipe-laden passage and a short block inside a long passage", () => {
    expect(blockIsCited("| Q1 | 1.500.000 |", ["| Q1 | 1.500.000 |"])).toBe(true);
    expect(blockIsCited("Bên vi phạm chịu phạt", ["Bên vi phạm chịu phạt 8% giá trị hợp đồng."])).toBe(true);
  });

  it("does not light unrelated blocks", () => {
    expect(blockIsCited("Thời hạn: 12 tháng", ["Bên vi phạm chịu phạt 8% giá trị hợp đồng."])).toBe(false);
    expect(blockIsCited("anything", [])).toBe(false);
  });
});
