import { describe, expect, it } from "vitest";

import type { Agent } from "@/lib/core/types";

import { scopeOfAgent } from "./scope";

describe("scopeOfAgent mock-core mapping", () => {
  it("preserves an unavailable KB name without misreporting the KB as deleted", () => {
    const scope = scopeOfAgent({
      id: "a1",
      name: "Agent",
      kbId: "kb-1",
      kbName: "",
      kbMissing: false,
    } as Agent);

    expect(scope.kb).toEqual({ id: "kb-1", name: "", missing: false });
  });
});
