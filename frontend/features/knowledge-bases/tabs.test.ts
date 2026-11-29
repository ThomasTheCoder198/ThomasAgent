import { describe, expect, it } from "vitest";

import { connectorsHref, kbTabHref, parseKbTab } from "./tabs";

describe("KB page tabs in the URL", () => {
  it("falls back to the list for a missing or unknown tab", () => {
    expect(parseKbTab(undefined)).toBe("list");
    expect(parseKbTab("nope")).toBe("list");
    expect(parseKbTab(["connectors"])).toBe("list");
    expect(parseKbTab("connectors")).toBe("connectors");
  });

  it("builds the deep link; the list has no query", () => {
    expect(kbTabHref("o 1", "list")).toBe("/orgs/o%201/knowledge-bases");
    expect(connectorsHref("o1")).toBe("/orgs/o1/knowledge-bases?tab=connectors");
  });
});
