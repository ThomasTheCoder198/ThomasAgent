import { StrictMode } from "react";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { LIST_SEARCH_DEBOUNCE_MS, type FetchPage } from "@/lib/pagination";

import { stubIntersectionObserver } from "./intersection-stub";
import { useCursorList } from "./useCursorList";

type Row = { id: string };
const rows = (...ids: string[]): Row[] => ids.map((id) => ({ id }));
const getId = (row: Row) => row.id;
const page = (data: Row[], cursor: string | null) => ({ data, page: { cursor, limit: 2 } });

afterEach(() => vi.unstubAllGlobals());

describe("useCursorList", () => {
  it("loads the first page, then the next one when the sentinel shows, and ends silently", async () => {
    const io = stubIntersectionObserver();
    const fetchPage = vi
      .fn<FetchPage<Row>>()
      .mockResolvedValueOnce(page(rows("a", "b"), "c1"))
      .mockResolvedValueOnce(page(rows("c"), null));
    const { result } = renderHook(() => useCursorList(fetchPage, { limit: 2, getId }));
    expect(result.current.status).toBe("loading");
    await waitFor(() => expect(result.current.items.map(getId)).toEqual(["a", "b"]));
    expect(result.current.hasMore).toBe(true);
    // The consumer attaches the sentinel once it renders it.
    function Probe() {
      const list = useCursorList(fetchPage, {
        limit: 2,
        getId,
        initial: { items: rows("a", "b"), page: { cursor: "c1", limit: 2 } },
      });
      return (
        <>
          <ul>
            {list.items.map((r) => (
              <li key={r.id}>{r.id}</li>
            ))}
          </ul>
          <div ref={list.sentinelRef} data-testid="end" />
        </>
      );
    }
    render(<Probe />);
    expect(io.count()).toBe(1);
    act(() => io.show());
    await waitFor(() => expect(screen.getByText("c")).toBeInTheDocument());
    expect(fetchPage).toHaveBeenLastCalledWith("c1", 2, "", expect.any(AbortSignal));
    expect(fetchPage).toHaveBeenCalledTimes(2);
  });

  it("starts from the server's page and continues at its cursor", async () => {
    const fetchPage = vi.fn<FetchPage<Row>>().mockResolvedValue(page(rows("c"), null));
    const { result } = renderHook(() =>
      useCursorList(fetchPage, {
        limit: 2,
        getId,
        initial: { items: rows("a", "b"), page: { cursor: "c1", limit: 2 } },
      }),
    );
    expect(result.current.items.map(getId)).toEqual(["a", "b"]);
    expect(fetchPage).not.toHaveBeenCalled();
    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.status).toBe("end"));
    expect(fetchPage).toHaveBeenCalledWith("c1", 2, "", expect.any(AbortSignal));
    expect(result.current.items.map(getId)).toEqual(["a", "b", "c"]);
  });

  it("drops a row it already has", async () => {
    const fetchPage = vi.fn<FetchPage<Row>>().mockResolvedValue(page(rows("b", "c"), null));
    const { result } = renderHook(() =>
      useCursorList(fetchPage, {
        limit: 2,
        getId,
        initial: { items: rows("a", "b"), page: { cursor: "c1", limit: 2 } },
      }),
    );
    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.items.map(getId)).toEqual(["a", "b", "c"]));
  });

  it("restarts from page one when q changes, and aborts the stale request", async () => {
    const signals: AbortSignal[] = [];
    const fetchPage = vi.fn<FetchPage<Row>>(async (_cursor, _limit, q, signal) => {
      signals.push(signal);
      // The first (unfiltered) request never lands: only a newer query can supersede it.
      if (!q) return new Promise<ReturnType<typeof page>>(() => undefined);
      return page(rows(q), null);
    });
    const { result, rerender } = renderHook(({ q }) => useCursorList(fetchPage, { limit: 2, getId, q }), {
      initialProps: { q: "" },
    });
    await waitFor(() => expect(fetchPage).toHaveBeenCalledTimes(1));
    rerender({ q: "kb" });
    // Debounced: nothing yet.
    expect(fetchPage).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(result.current.items.map(getId)).toEqual(["kb"]), {
      timeout: LIST_SEARCH_DEBOUNCE_MS * 6,
    });
    expect(fetchPage).toHaveBeenLastCalledWith(null, 2, "kb", expect.any(AbortSignal));
    expect(signals[0]?.aborted).toBe(true);
  });

  it("keeps the loaded rows on a failed page and retries that page", async () => {
    const fetchPage = vi
      .fn<FetchPage<Row>>()
      .mockRejectedValueOnce(new ApiError(ErrorCode.INTERNAL_ERROR, "x", 500, undefined, "req_1"))
      .mockResolvedValueOnce(page(rows("c"), null));
    const { result } = renderHook(() =>
      useCursorList(fetchPage, {
        limit: 2,
        getId,
        initial: { items: rows("a", "b"), page: { cursor: "c1", limit: 2 } },
      }),
    );
    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.status).toBe("error"));
    expect(result.current.requestId).toBe("req_1");
    expect(result.current.items.map(getId)).toEqual(["a", "b"]);
    act(() => result.current.retry());
    await waitFor(() => expect(result.current.status).toBe("end"));
    expect(result.current.items.map(getId)).toEqual(["a", "b", "c"]);
  });
});

describe("useCursorList in React Strict Mode", () => {
  it("still completes the first load after the simulated unmount cancels it", async () => {
    const fetchPage = vi.fn<FetchPage<Row>>().mockResolvedValue(page(rows("a"), null));
    const { result } = renderHook(() => useCursorList(fetchPage, { limit: 2, getId }), {
      wrapper: StrictMode,
    });
    await waitFor(() => expect(result.current.items.map(getId)).toEqual(["a"]));
    expect(result.current.status).toBe("end");
  });
});

describe("search refresh", () => {
  it("keeps rows, ignores out-of-order responses, and replaces with empty results", async () => {
    const pending: { resolve: (value: ReturnType<typeof page>) => void; signal: AbortSignal }[] = [];
    const fetchPage = vi.fn<FetchPage<Row>>(
      (_cursor, _limit, _q, signal) => new Promise((resolve) => pending.push({ resolve, signal })),
    );
    const { result, rerender } = renderHook(
      ({ q }) =>
        useCursorList(fetchPage, {
          limit: 2,
          getId,
          q,
          initial: { items: rows("old"), page: { cursor: null, limit: 2 } },
        }),
      { initialProps: { q: "" } },
    );
    rerender({ q: "a" });
    await waitFor(() => expect(pending).toHaveLength(1));
    expect(result.current.status).toBe("refreshing");
    expect(result.current.items).toEqual(rows("old"));
    rerender({ q: "b" });
    await waitFor(() => expect(pending).toHaveLength(2));
    expect(pending[0]!.signal.aborted).toBe(true);
    await act(async () => pending[1]!.resolve(page([], null)));
    expect(result.current.items).toEqual([]);
    expect(result.current.status).toBe("end");
    await act(async () => pending[0]!.resolve(page(rows("stale"), null)));
    expect(result.current.items).toEqual([]);
  });

  it("normalizes queries and does not refetch for whitespace-only edits", async () => {
    const fetchPage = vi.fn<FetchPage<Row>>().mockResolvedValue(page(rows("match"), null));
    const { rerender } = renderHook(
      ({ q }) =>
        useCursorList(fetchPage, {
          limit: 2,
          getId,
          q,
          initial: { items: rows("old"), page: { cursor: null, limit: 2 } },
        }),
      { initialProps: { q: "" } },
    );
    rerender({ q: "   " });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, LIST_SEARCH_DEBOUNCE_MS * 2));
    });
    expect(fetchPage).not.toHaveBeenCalled();
    rerender({ q: " match " });
    await waitFor(() => expect(fetchPage).toHaveBeenCalledWith(null, 2, "match", expect.any(AbortSignal)));
    rerender({ q: "match  " });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, LIST_SEARCH_DEBOUNCE_MS * 2));
    });
    expect(fetchPage).toHaveBeenCalledTimes(1);
  });

  it("retries a failed search from page one while retaining old rows", async () => {
    const fetchPage = vi
      .fn<FetchPage<Row>>()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(page(rows("new"), null));
    const { result, rerender } = renderHook(
      ({ q }) =>
        useCursorList(fetchPage, {
          limit: 2,
          getId,
          q,
          initial: { items: rows("old"), page: { cursor: "old-cursor", limit: 2 } },
        }),
      { initialProps: { q: "" } },
    );
    rerender({ q: "new" });
    await waitFor(() => expect(result.current.status).toBe("error"));
    expect(result.current.items).toEqual(rows("old"));
    act(() => result.current.retry());
    await waitFor(() => expect(result.current.items).toEqual(rows("new")));
    expect(fetchPage).toHaveBeenLastCalledWith(null, 2, "new", expect.any(AbortSignal));
  });
});
