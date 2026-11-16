import { describe, expect, it } from "vitest";

import { CITE_GROUP_CLASS, remarkCitations } from "./remark-citations";

type TestNode = { type: string; value?: string; children?: TestNode[]; data?: Record<string, unknown> };

function paragraph(value: string): { type: string; children: TestNode[] } {
  return { type: "root", children: [{ type: "paragraph", children: [{ type: "text", value }] }] };
}

function inline(tree: { children: TestNode[] }): TestNode[] {
  return tree.children[0]?.children ?? [];
}

describe("remarkCitations clusters", () => {
  const sectionOf = (n: number) => (n === 3 ? "Làm thêm giờ" : "Nghỉ phép năm");

  it("folds repeats of one section in a cluster into the first pill's `more`", () => {
    const tree = paragraph("Ngày phép.[1][2.3][3]");
    remarkCitations({ known: new Set([1, 2, 3]), sectionOf })(tree);
    const refs = inline(tree)[1]?.children?.filter((c) => c.type === "citeRef");
    expect(refs).toHaveLength(2);
    expect(refs?.[0]?.data).toMatchObject({ hProperties: { n: 1, more: "2.3" } });
    expect(refs?.[1]?.data).toMatchObject({ hProperties: { n: 3 } });
  });

  it("never folds across a sentence", () => {
    const tree = paragraph("Một.[1] Hai.[2]");
    remarkCitations({ known: new Set([1, 2]), sectionOf })(tree);
    expect(inline(tree).filter((c) => c.type === "citeGroup")).toHaveLength(2);
  });
});

describe("remarkCitations", () => {
  it("turns known markers into cite-ref nodes inside no-wrap groups", () => {
    const tree = paragraph("Thời hạn 14 ngày.[1] Phí 5%.[4]");
    remarkCitations({ known: new Set([1, 4]) })(tree);
    const children = inline(tree);
    expect(children.map((c) => c.type)).toEqual(["text", "citeGroup", "text", "citeGroup"]);
    expect(children[1]?.children?.[1]).toMatchObject({ data: { hName: "cite-ref", hProperties: { n: 1 } } });
  });

  it("keeps the last word with its punctuation and the pill together", () => {
    const tree = paragraph("không phụ thuộc thời hạn.[5]");
    remarkCitations({ known: new Set([5]) })(tree);
    const [free, grouped] = inline(tree);
    expect(free).toEqual({ type: "text", value: "không phụ thuộc thời " });
    expect(grouped?.data).toMatchObject({ hName: "span", hProperties: { className: [CITE_GROUP_CLASS] } });
    expect(grouped?.children?.map((c) => c.value ?? c.type)).toEqual(["hạn.", "citeRef"]);
  });

  it("leaves unknown markers as plain text so the model cannot invent a source", () => {
    const tree = paragraph("Không có nguồn [9].");
    remarkCitations({ known: new Set([1]) })(tree);
    expect(inline(tree)).toEqual([{ type: "text", value: "Không có nguồn [9]." }]);
  });

  it("reads a block label [n.k] as a roundel of source n and keeps the block", () => {
    const tree = paragraph("Thời hạn kéo dài lên 30 ngày.[1.2]");
    remarkCitations({ known: new Set([1]) })(tree);
    const [, grouped] = inline(tree);
    expect(grouped?.children?.map((c) => c.value ?? c.type)).toEqual(["ngày.", "citeRef"]);
    expect(grouped?.children?.[1]).toMatchObject({
      data: { hName: "cite-ref", hProperties: { n: 1, block: 2 } },
    });
  });

  it("keeps [n] without a block and leaves [n.k] of an unknown source as plain text", () => {
    const tree = paragraph("Có nguồn.[1] Không có nguồn [9.1].");
    remarkCitations({ known: new Set([1]) })(tree);
    const children = inline(tree);
    expect(children.map((c) => c.type)).toEqual(["text", "citeGroup", "text"]);
    expect(children[1]?.children?.[1]).toMatchObject({ data: { hProperties: { n: 1 } } });
    expect(children[1]?.children?.[1]?.data?.hProperties).not.toHaveProperty("block");
    expect(children[2]).toEqual({ type: "text", value: " Không có nguồn [9.1]." });
  });

  it("does not rewrite a marker inside a Markdown link or URL", () => {
    const link = {
      type: "link",
      url: "https://example.test/[1]",
      children: [{ type: "text", value: "https://example.test/[1]" }],
    };
    const tree = { type: "root", children: [{ type: "paragraph", children: [link] }] };
    remarkCitations({ known: new Set([1]) })(tree);
    expect(link.children).toEqual([{ type: "text", value: "https://example.test/[1]" }]);
  });

  it("puts adjacent markers in one group so they never split across lines", () => {
    const tree = paragraph("Điều kiện A.[1][2] Tiếp.");
    remarkCitations({ known: new Set([1, 2]) })(tree);
    const children = inline(tree);
    expect(children.map((c) => c.type)).toEqual(["text", "citeGroup", "text"]);
    expect(children[1]?.children?.map((c) => c.value ?? c.type)).toEqual(["A.", "citeRef", "citeRef"]);
  });
});
