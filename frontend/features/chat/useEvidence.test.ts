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

describe("useEvidence pill selection", () => {
  it("selects a pill only while its source is shown in the open Evidence tab", () => {
    const { result } = renderHook(() => useEvidence(false));
    act(() => result.current.cite("m1", 2));
    expect(result.current.selectedFor("m1")).toBe(2);
    expect(result.current.selectedFor("m2")).toBeUndefined();
    act(() => result.current.setTab("inspector"));
    expect(result.current.selectedFor("m1")).toBeUndefined();
    act(() => result.current.setTab("evidence"));
    expect(result.current.selectedFor("m1")).toBe(2);
    act(() => result.current.close());
    expect(result.current.selectedFor("m1")).toBeUndefined();
  });
});

