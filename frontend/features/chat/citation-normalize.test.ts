import { describe, expect, it } from "vitest";

import { normalizeCitations } from "./citation-normalize";

const known = new Set([1, 2, 3]);
const fix = (text: string) => normalizeCitations(text, known);

describe("normalizeCitations", () => {
  it("moves a bold bullet label to the end of its sentence and merges the duplicate", () => {
    expect(fix("**[1]** – Tài liệu này là chính sách của công ty[1].")).toBe(
      "Tài liệu này là chính sách của công ty.[1]",
    );
  });

  it("moves a list item label and drops non-numeric brackets of the label", () => {
    expect(fix("- **[2] [S9-datalab.md] [Setup]** - Cài đặt xong.")).toBe("- Cài đặt xong.[2]");
  });

  it("puts a marker written after the sentence gap right after the full stop", () => {
    expect(fix("Có 14 ngày phép. [1] Hết năm thì mất.")).toBe("Có 14 ngày phép.[1] Hết năm thì mất.");
  });

  it("moves a marker written before the full stop behind it", () => {
    expect(fix("Có 14 ngày phép [1].")).toBe("Có 14 ngày phép.[1]");
    expect(fix("Có 14 ngày phép[1].")).toBe("Có 14 ngày phép.[1]");
  });

  it("keeps adjacent markers together", () => {
    expect(fix("Điều kiện A. [2][3]")).toBe("Điều kiện A.[2][3]");
    expect(fix("Điều kiện A [2][3].")).toBe("Điều kiện A.[2][3]");
  });

  it("keeps [n.k] block markers", () => {
    expect(fix("Điều kiện A [1.2].")).toBe("Điều kiện A.[1.2]");
  });

  it("leaves unknown source numbers untouched", () => {
    expect(fix("Điều kiện A [9].")).toBe("Điều kiện A [9].");
    expect(fix("[9] Điều kiện A.")).toBe("[9] Điều kiện A.");
  });

  it("leaves file-name brackets and code untouched", () => {
    expect(fix("Xem [S9-datalab.md] nhé.")).toBe("Xem [S9-datalab.md] nhé.");
    expect(fix("Dùng `a [1].` và\n```\n[1] x [2].\n```")).toBe("Dùng `a [1].` và\n```\n[1] x [2].\n```");
  });

  it("does nothing without known sources", () => {
    expect(normalizeCitations("A [1].", new Set())).toBe("A [1].");
  });

  it("is idempotent", () => {
    const once = fix("**[1]** – A b[1]. C d [2].");
    expect(fix(once)).toBe(once);
  });
});
