import { describe, expect, it } from "vitest";
import enMessages from "@/messages/en.json";
import viMessages from "@/messages/vi.json";
import { suggestSlug, validateMcp, MCP_NAME_MAX } from "./validation";
const input = {
  name: "Notes",
  slug: "notes",
  url: "https://notes.example/mcp",
  transport: "streamable_http",
  authKind: "none",
} as const;
describe("MCP input validation", () => {
  it("leaves the HTTP allowlist decision to core", () => {
    expect(validateMcp({ ...input, url: "http://localhost:8091/mcp" })).toEqual([]);
  });
  it.each([
    "file:///tmp/notes",
    "javascript:alert(1)",
    "https://owner:password@example.com",
    "https://example.com/#fragment",
    "relative",
  ])("refuses unsafe URL %s", (url) => {
    expect(validateMcp({ ...input, url })).toContainEqual({ field: "url", code: "INVALID" });
  });
  it.each([
    "host",
    "Cookie",
    "Content-Length",
    "Transfer-Encoding",
    "Connection",
    "Mcp-Session-Id",
    "X:Key",
    "x".repeat(65),
    "",
  ])("refuses invalid secret header %s", (headerName) => {
    expect(validateMcp({ ...input, authKind: "header", headerName })).toContainEqual({
      field: "headerName",
      code: "INVALID",
    });
  });
  it.each(["x", "has-dash", "has_underscore", "1notes", "a".repeat(21)])(
    "refuses invalid slug %s",
    (slug) => {
      expect(validateMcp({ ...input, slug })).toContainEqual({ field: "slug", code: "INVALID" });
    },
  );
  it("bounds names by Unicode characters", () => {
    expect(validateMcp({ ...input, name: "🌿".repeat(MCP_NAME_MAX) })).toEqual([]);
    expect(validateMcp({ ...input, name: "a".repeat(MCP_NAME_MAX + 1) })).toContainEqual({
      field: "name",
      code: "INVALID",
    });
  });
  it("normalizes Vietnamese slug suggestions", () => {
    expect(suggestSlug("123 Đọc ghi chú!")).toBe("docghichu");
  });
});

describe("MCP placeholders", () => {
  it.each([
    ["vi", viMessages],
    ["en", enMessages],
  ])("the %s slug example is a valid slug", (_locale, messages) => {
    expect(validateMcp({ ...input, slug: messages.mcp.placeholder.slug })).toEqual([]);
  });
});
