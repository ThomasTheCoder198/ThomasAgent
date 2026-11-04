import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { nextReveal, REVEAL_DRAIN_MS, useSmoothText } from "./useSmoothText";

let frames: FrameRequestCallback[] = [];
const flush = (count: number) => {
  for (let i = 0; i < count; i += 1) {
    const pending = frames;
    frames = [];
    act(() => pending.forEach((cb) => cb(0)));
  }
};

function mockReducedMotion(reduced: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: reduced && query.includes("reduced-motion"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
    onchange: null,
  })) as typeof window.matchMedia;
}

describe("nextReveal", () => {
  it("catches up faster on a big backlog than on a small one", () => {
    const big = "a".repeat(10) + " " + "b ".repeat(400);
    expect(nextReveal(big, 0, true)).toBeGreaterThan(nextReveal("ab cd ef gh", 0, true));
  });

  it("stops at a word end while the stream is live and holds a growing word", () => {
    expect(nextReveal("hello wor", 0, true)).toBe(5);
    expect(nextReveal("hello wor", 6, true)).toBe(6);
    expect(nextReveal("hello wor", 6, false)).toBe(9);
  });

  it("never ends inside a [n] marker", () => {
    const text = "Xong rồi.[12] Tiếp";
    for (let shown = 0; shown < text.length; shown += 1) {
      const next = nextReveal(text, shown, true);
      const slice = text.slice(0, next);
      expect(slice.lastIndexOf("[") <= slice.lastIndexOf("]")).toBe(true);
    }
  });

  it("holds an unclosed marker back while live", () => {
    expect(nextReveal("Xong.[1", 0, true)).toBeLessThanOrEqual("Xong.".length);
  });
});

describe("useSmoothText", () => {
  beforeEach(() => {
    frames = [];
    mockReducedMotion(false);
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => frames.push(cb));
    vi.stubGlobal("cancelAnimationFrame", () => undefined);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("reveals a live text progressively, never beyond what arrived", () => {
    const text = "Công ty cho mỗi nhân viên 14 ngày phép có lương mỗi năm theo quy định.";
    const { result } = renderHook(() => useSmoothText(text, true));
    expect(result.current).toBe("");
    flush(1);
    expect(result.current.length).toBeGreaterThan(0);
    expect(result.current.length).toBeLessThan(text.length);
    flush(200);
    expect(result.current.length).toBeLessThanOrEqual(text.length);
    expect(text.startsWith(result.current)).toBe(true);
  });

  it("drains the backlog within the drain time once the stream ends", () => {
    const text = "từ ".repeat(300);
    const { result, rerender } = renderHook(({ active }) => useSmoothText(text, active), {
      initialProps: { active: true },
    });
    flush(3);
    rerender({ active: false });
    flush(Math.ceil(REVEAL_DRAIN_MS / (1000 / 60)) + 2);
    expect(result.current).toBe(text);
  });

  it("shows a finished message whole at once", () => {
    const { result } = renderHook(() => useSmoothText("lịch sử", false));
    expect(result.current).toBe("lịch sử");
  });

  it("passes the text through under reduced motion", () => {
    mockReducedMotion(true);
    const { result } = renderHook(() => useSmoothText("ngay lập tức", true));
    expect(result.current).toBe("ngay lập tức");
  });
});
