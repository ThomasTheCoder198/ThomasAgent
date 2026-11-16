import { describe, expect, it } from "vitest";

import { ORG_NAME_MAX_LENGTH, orgHome, switchTargetFor, validateOrgName } from "./contract";

describe("org name validation mirrors core", () => {
  it("trims, bounds and rejects control characters", () => {
    expect(validateOrgName("   ")).toBe("required");
    expect(validateOrgName("ư".repeat(ORG_NAME_MAX_LENGTH + 1))).toBe("tooLong");
    expect(validateOrgName("Acme\u0000")).toBe("invalid");
    expect(validateOrgName("  Công ty Acme ")).toBeNull();
  });
  it("links to the org's Knowledge Bases", () => {
    expect(orgHome("a b")).toBe("/orgs/a%20b/knowledge-bases");
  });
  it("switches into a new chat, except inside the Knowledge Bases section", () => {
    for (const path of ["/chat", "/chat/c1", "/agents", "/usage", "/settings", "/tools"])
      expect(switchTargetFor(path)).toBe("chat");
    for (const path of ["/orgs/o1/knowledge-bases", "/orgs/o1/anything", "/knowledge-bases"])
      expect(switchTargetFor(path)).toBe("knowledge-bases");
  });
});
