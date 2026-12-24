import { StrictMode } from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { cursorSource, usePagedList, type PageSource } from "./usePagedList";

const items = ["a", "b", "c", "d", "e", "f", "g"];

/** A source over a whole array: the cursor is the stringified offset. */
function arraySource<T>(all: readonly T[], limit: number): PageSource<T> {
  return async (cursor) => {
    const start = cursor ? Number(cursor) : 0;
    const end = start + limit;
    return { items: all.slice(start, end), next: end < all.length ? String(end) : null };
  };
}

describe("usePagedList over an array", () => {
  it("pages forward and back with a cursor stack", async () => {
    const { result } = renderHook(() => usePagedList(arraySource(items, 3)));
    await waitFor(() => expect(result.current.items).toEqual(["a", "b", "c"]));
    expect(result.current.page).toBe(1);
    expect(result.current.canPrev).toBe(false);
    expect(result.current.canNext).toBe(true);
    act(() => result.current.next());
    await waitFor(() => expect(result.current.items).toEqual(["d", "e", "f"]));
    expect(result.current.page).toBe(2);
    act(() => result.current.next());
    await waitFor(() => expect(result.current.items).toEqual(["g"]));
    expect(result.current.canNext).toBe(false);
    act(() => result.current.prev());
    await waitFor(() => expect(result.current.items).toEqual(["d", "e", "f"]));
    expect(result.current.page).toBe(2);
  });
});

describe("usePagedList over a cursor API", () => {
  it("keeps the page on screen when the next one fails, and retry asks for it again", async () => {
    const fetchPage = vi
      .fn()
      .mockResolvedValueOnce({ data: ["a"], page: { cursor: "c1", limit: 1 } })
      .mockRejectedValueOnce(new Error("down"))
      .mockResolvedValueOnce({ data: ["b"], page: { cursor: null, limit: 1 } });
    const { result } = renderHook(() => usePagedList(cursorSource(fetchPage, 1)));
    await waitFor(() => expect(result.current.items).toEqual(["a"]));
    act(() => result.current.next());
    await waitFor(() => expect(result.current.failed).toBe(true));
    expect(result.current.items).toEqual(["a"]);
    expect(result.current.page).toBe(1);
    act(() => result.current.retry());
    await waitFor(() => expect(result.current.items).toEqual(["b"]));
    expect(result.current.page).toBe(2);
    expect(fetchPage).toHaveBeenLastCalledWith("c1", 1, "", expect.any(AbortSignal));
  });
});

describe("usePagedList under React Strict Mode", () => {
  it("sends one request: the dev double mount must not fire and abort a first one", async () => {
    const fetchPage = vi.fn().mockResolvedValue({ data: ["a"], page: { cursor: null, limit: 1 } });
    const { result } = renderHook(() => usePagedList(cursorSource(fetchPage, 1)), { wrapper: StrictMode });
    await waitFor(() => expect(result.current.items).toEqual(["a"]));
    expect(fetchPage).toHaveBeenCalledTimes(1);
    expect(result.current.failed).toBe(false);
  });
});

describe("usePagedList resetKey", () => {
  it("goes back to page one and keeps the old rows until the new search answers", async () => {
    const answers = new Map<string, (r: unknown) => void>();
    const fetchPage = vi.fn(
      (cursor: string | null, _limit: number, q: string) =>
        new Promise((resolve) => answers.set(`${q}|${cursor ?? ""}`, resolve)),
    );
    const { result, rerender } = renderHook(
      ({ q }) => usePagedList(cursorSource(fetchPage as never, 1, q), q),
      { initialProps: { q: "" } },
    );
    expect(result.current.settled).toBe(false);
    await waitFor(() => expect(answers.has("|")).toBe(true));
    act(() => answers.get("|")?.({ data: ["a"], page: { cursor: "c1", limit: 1 } }));
    await waitFor(() => expect(result.current.items).toEqual(["a"]));
    expect(result.current.settled).toBe(true);

    rerender({ q: "x" });
    expect(result.current.items).toEqual(["a"]);
    expect(result.current.loading).toBe(true);
    expect(result.current.settled).toBe(true);
    await waitFor(() => expect(answers.has("x|")).toBe(true));
    act(() => answers.get("x|")?.({ data: [], page: { cursor: null, limit: 1 } }));
    await waitFor(() => expect(result.current.items).toEqual([]));
    expect(result.current.page).toBe(1);
  });

  it("ignores a stale answer: the first search answers after the second", async () => {
    const answers = new Map<string, (r: unknown) => void>();
    const fetchPage = vi.fn(
      (_cursor: string | null, _limit: number, q: string, signal: AbortSignal) =>
        new Promise((resolve, reject) => {
          answers.set(q, resolve);
          signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        }),
    );
    const { result, rerender } = renderHook(
      ({ q }) => usePagedList(cursorSource(fetchPage as never, 1, q), q),
      { initialProps: { q: "a" } },
    );
    await waitFor(() => expect(answers.has("a")).toBe(true));
    rerender({ q: "ab" });
    await waitFor(() => expect(answers.has("ab")).toBe(true));
    act(() => answers.get("a")?.({ data: ["old"], page: { cursor: null, limit: 1 } }));
    act(() => answers.get("ab")?.({ data: ["new"], page: { cursor: null, limit: 1 } }));
    await waitFor(() => expect(result.current.items).toEqual(["new"]));
    expect(result.current.failed).toBe(false);
  });
});
