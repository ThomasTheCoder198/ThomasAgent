import { StrictMode } from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { arraySource, cursorSource, usePagedList } from "./usePagedList";

const items = ["a", "b", "c", "d", "e", "f", "g"];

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
