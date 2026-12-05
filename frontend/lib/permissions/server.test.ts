import { describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));

const { canServer } = await import("./server");

const me = { kind: "member" as const, memberships: [{ orgId: "a", permissions: ["tools.read"] }] };

describe("canServer", () => {
  it("answers from the membership of the given org", () => {
    expect(canServer(me, "a", "tools.read")).toBe(true);
    expect(canServer(me, "a", "tools.create")).toBe(false);
    expect(canServer(me, "b", "tools.read")).toBe(false);
    expect(canServer(me, null, "tools.read")).toBe(false);
  });

  it("passes the platform admin everywhere", () => {
    expect(canServer({ kind: "platform_admin", memberships: [] }, "z", "members.delete")).toBe(true);
  });
});
