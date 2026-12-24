import { describe, expect, it } from "vitest";

import { matchesSearch } from "./source-filter";
import type { AgentSource } from "./tool-source";

const source = (over: Partial<AgentSource>): AgentSource => ({
  sourceId: "s",
  name: "Máy chủ Đơn hàng",
  slug: "orders",
  toolCount: 2,
  line: "mcp",
  href: "/tools/mcp/s",
  status: "ok",
  ...over,
});

describe("source filter", () => {
  it("matches pinned draft rows by name or slug, ignoring case and Vietnamese accents like core", () => {
    expect(matchesSearch(source({}), "MÁY CHỦ")).toBe(true);
    expect(matchesSearch(source({}), "may chu don")).toBe(true);
    expect(matchesSearch(source({ name: "Khách hàng" }), "KHACH")).toBe(true);
    expect(matchesSearch(source({ name: "Đồng bộ" }), "dong bo")).toBe(true);
    expect(matchesSearch(source({ name: "Đồng bộ" }), "DONG")).toBe(true);
    expect(matchesSearch(source({ slug: "đồng-bộ" }), "dong-bo")).toBe(true);
    expect(matchesSearch(source({ name: "Plain" }), "%")).toBe(false);
    expect(matchesSearch(source({}), "ORD")).toBe(true);
    expect(matchesSearch(source({}), "billing")).toBe(false);
    expect(matchesSearch(source({}), "  ")).toBe(true);
  });
});
