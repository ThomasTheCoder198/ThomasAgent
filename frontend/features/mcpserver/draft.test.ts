import { describe, expect, it } from "vitest";

import type { McpKey } from "@/lib/core/types";

import { claudeCommand, draftOfKey, emptyDraft, slugOf, toInput, toPatch, validateKeyDraft } from "./draft";

const NOW = new Date("2026-11-16T10:00:00");
const ok = { ...emptyDraft, name: "Claude Code" };

describe("validateKeyDraft bounds", () => {
  it.each([
    ["empty name", { name: "" }, { name: "required" }],
    ["blank name", { name: "   " }, { name: "required" }],
    ["80-rune name", { name: "a".repeat(80) }, {}],
    ["81-rune name", { name: "a".repeat(81) }, { name: "tooLong" }],
    ["80 multi-byte runes", { name: "đ".repeat(80) }, {}],
    ["rate empty", { rate: "" }, {}],
    ["rate 0", { rate: "0" }, { rate: "range" }],
    ["rate 1", { rate: "1" }, {}],
    ["rate 600", { rate: "600" }, {}],
    ["rate 601", { rate: "601" }, { rate: "range" }],
    ["rate 1.5", { rate: "1.5" }, { rate: "invalid" }],
    ["cap empty", { cap: "" }, {}],
    ["cap 0", { cap: "0" }, { cap: "tooSmall" }],
    ["cap 0,5 (comma)", { cap: "0,5" }, {}],
    ["cap abc", { cap: "abc" }, { cap: "invalid" }],
    ["past date", { expiry: "date", date: "2026-11-15" }, { expiresAt: "past" }],
    ["today", { expiry: "date", date: "2026-11-16" }, {}],
    ["no date picked", { expiry: "date", date: "" }, { expiresAt: "invalid" }],
    ["30 days", { expiry: "30" }, {}],
  ] as const)("%s", (_label, patch, expected) => {
    expect(validateKeyDraft({ ...ok, ...patch } as typeof ok, NOW)).toEqual(expected);
  });

  it("keeps an untouched past expiry valid on edit", () => {
    const draft = { ...ok, expiry: "date" as const, date: "2026-11-01" };
    expect(validateKeyDraft(draft, NOW, new Date("2026-11-01T12:00:00").toISOString())).toEqual({});
  });
});

describe("toInput / toPatch", () => {
  it("trims the name and says empty as null", () => {
    expect(toInput({ ...ok, name: "  Claude Code  " }, NOW)).toEqual({
      name: "Claude Code",
      ratePerMinute: null,
      dailyCapUsd: null,
      expiresAt: null,
    });
  });

  it("builds numbers and a preset expiry", () => {
    const input = toInput({ ...ok, rate: "30", cap: "5,5", expiry: "7" }, NOW);
    expect(input).toMatchObject({ ratePerMinute: 30, dailyCapUsd: 5.5 });
    expect(input.expiresAt).toBe(new Date(NOW.getTime() + 7 * 86_400_000).toISOString());
  });

  const key: McpKey = {
    id: "k",
    name: "Old",
    keyPrefix: "mcp_abcd",
    status: "expired",
    ratePerMinute: 30,
    dailyCapUsd: null,
    expiresAt: new Date("2026-11-01T12:00:00").toISOString(),
    lastUsedAt: null,
    callsToday: 0,
    spendTodayUsd: 0,
    createdAt: "2026-10-01T00:00:00Z",
  };

  it("sends only what changed", () => {
    expect(toPatch({ ...draftOfKey(key), name: "New" }, key, NOW)).toEqual({ name: "New" });
    expect(toPatch({ ...draftOfKey(key), expiry: "never" }, key, NOW)).toEqual({ expiresAt: null });
    expect(toPatch({ ...draftOfKey(key), cap: "2" }, key, NOW)).toEqual({ dailyCapUsd: 2 });
  });
});

describe("claudeCommand", () => {
  it("fills the secret or the <key> placeholder", () => {
    expect(claudeCommand("hr", "https://mcp.test/a")).toBe(
      'claude mcp add --transport http hr https://mcp.test/a --header "Authorization: Bearer <key>"',
    );
    expect(claudeCommand("hr", "https://mcp.test/a", "mcp_secret")).toContain("Bearer mcp_secret");
  });

  it("slugs the Agent name: lower-case, no accents, other characters → -", () => {
    expect(slugOf("Trợ lý Nhân sự", "x")).toBe("tro-ly-nhan-su");
    expect(slugOf("  Đức & Co. #1 ", "x")).toBe("duc-co-1");
    expect(slugOf("!!!", "fallback")).toBe("fallback");
  });
});
