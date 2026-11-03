import { describe, expect, it } from "vitest";

import { parseWidget } from "./schema";

describe("declarative widget boundary", () => {
  it("accepts connect with an RFC3339 expiry and strips extra keys", () => {
    expect(
      parseWidget({
        type: "connect",
        toolkit: "github",
        url: "https://connect.composio.dev/demo",
        expiresAt: "2026-11-03T10:00:00+07:00",
        html: "ignored",
      }),
    ).toEqual({
      type: "connect",
      toolkit: "github",
      url: "https://connect.composio.dev/demo",
      expiresAt: "2026-11-03T10:00:00+07:00",
    });
  });

  it("drops unsafe connect URLs", () => {
    expect(
      parseWidget({
        type: "connect",
        toolkit: "github",
        url: "javascript:alert(1)",
        expiresAt: "2026-11-03T10:00:00Z",
      }),
    ).toEqual({ type: "connect", toolkit: "github", url: undefined, expiresAt: "2026-11-03T10:00:00Z" });
  });

  it.each(["invalid", "2026-11-03", "2026-02-30T10:00:00Z", "2026-11-03T10:00:00"])(
    "rejects invalid connect expiry %s",
    (expiresAt) => {
      expect(
        parseWidget({ type: "connect", toolkit: "github", url: "https://example.com", expiresAt }),
      ).toBeUndefined();
    },
  );
  it("accepts the four supported types and ignores extra keys", () => {
    expect(
      parseWidget({ type: "table", columns: [{ key: "a", label: "A" }], rows: [{ a: 1 }], html: "bad" }),
    ).toEqual({ type: "table", columns: [{ key: "a", label: "A" }], rows: [{ a: 1 }], omitted: 0 });
    expect(parseWidget({ type: "cards", items: [{ title: "A", extra: true }] })).toEqual({
      type: "cards",
      items: [{ title: "A" }],
      omitted: 0,
    });
    expect(parseWidget({ type: "file", name: "A", url: "https://example.com/a" })?.type).toBe("file");
    expect(
      parseWidget({ type: "chart", kind: "line", x: ["A"], series: [{ name: "S", values: [1] }] })?.type,
    ).toBe("chart");
  });

  it("caps rows and cards with an exact omitted count", () => {
    const table = parseWidget({
      type: "table",
      columns: [{ key: "a", label: "A" }],
      rows: Array.from({ length: 203 }, () => ({ a: "v" })),
    });
    expect(table?.type === "table" && [table.rows.length, table.omitted]).toEqual([200, 3]);
    const cards = parseWidget({ type: "cards", items: Array.from({ length: 52 }, () => ({ title: "A" })) });
    expect(cards?.type === "cards" && [cards.items.length, cards.omitted]).toEqual([50, 2]);
  });

  it.each(["javascript:alert(1)", "http://example.com", "data:text/html,x", "/relative", "//example.com"])(
    "drops unsafe URLs: %s",
    (url) => {
      expect(parseWidget({ type: "cards", items: [{ title: "A", url, image: url }] })).toEqual({
        type: "cards",
        items: [{ title: "A", url: undefined, image: undefined }],
        omitted: 0,
      });
      expect(parseWidget({ type: "file", name: "A", url })).toEqual({
        type: "file",
        name: "A",
        url: undefined,
      });
    },
  );

  it.each([
    undefined,
    null,
    [],
    { type: "connect", toolkit: "x", url: "https://example.com", expiresAt: "2099-01-01" },
    { type: "future" },
    { type: "table", columns: [], rows: [] },
    { type: "file", name: "A" },
    { type: "file", name: "A", url: 1 },
    { type: "cards", items: [{ title: 2 }] },
    { type: "chart", kind: "pie", x: [], series: [] },
    { type: "chart", kind: "bar", x: ["A"], series: [{ name: "S", values: [] }] },
    { type: "chart", kind: "line", x: ["A"], series: [{ name: "S", values: [Infinity] }] },
  ])("rejects malformed or unknown data %j", (value) => {
    expect(parseWidget(value)).toBeUndefined();
  });

  it("limits total chart points across series", () => {
    const chart = (count: number) => ({
      type: "chart",
      kind: "bar",
      x: Array.from({ length: count }, (_, i) => String(i)),
      series: [
        { name: "A", values: Array(count).fill(1) },
        { name: "B", values: Array(count).fill(2) },
      ],
    });
    expect(parseWidget(chart(250))?.type).toBe("chart");
    expect(parseWidget(chart(251))).toBeUndefined();
  });
});
