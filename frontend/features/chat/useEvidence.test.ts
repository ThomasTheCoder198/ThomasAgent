import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useEvidence } from "./useEvidence";

describe("useEvidence block selection (R10)", () => {
  it("keeps k of an [n.k] citation and drops it for a plain [n]", () => {
    const { result } = renderHook(() => useEvidence(false));
    act(() => result.current.cite("m1", 1, 2));
    expect(result.current).toMatchObject({ open: true, n: 1, block: 2 });
    act(() => result.current.cite("m1", 1));
    expect(result.current.block).toBeUndefined();
  });

  it("clears the block when a source or tag is picked in the panel", () => {
    const { result } = renderHook(() => useEvidence(false));
    act(() => result.current.cite("m1", 1, 2));
    act(() => result.current.selectInMessage(2));
    expect(result.current).toMatchObject({ n: 2, block: undefined });
  });
});
