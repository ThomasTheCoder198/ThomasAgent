"use client";

import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type Dispatch,
  type MutableRefObject,
  type SetStateAction,
} from "react";

import { ApiError } from "@/lib/api/client";
import {
  LIST_LOAD_MARGIN_PX,
  LIST_SEARCH_DEBOUNCE_MS,
  type FetchPage,
  type PageMeta,
} from "@/lib/pagination";

export type CursorListStatus = "idle" | "loading" | "loadingMore" | "refreshing" | "error" | "end";

type Options<T> = {
  limit: number;
  /** Search text; changing it (after the debounce) restarts the list from the first page. */
  q?: string;
  /** A first page the server already fetched; loading continues from its cursor. */
  initial?: { items: T[]; page: PageMeta };
  getId: (item: T) => string;
  /** Set false to hold the first fetch (a closed menu). */
  enabled?: boolean;
  /** How far before the end of the list the next page starts loading; a short menu passes 0 so it loads on scroll. */
  loadMarginPx?: number;
};

export type CursorList<T> = {
  items: T[];
  status: CursorListStatus;
  requestId?: string;
  hasMore: boolean;
  loadMore: () => void;
  retry: () => void;
  reset: () => void;
  /** Callback ref for the element at the end of the scroll area; entering view loads the next page. */
  sentinelRef: (node: Element | null) => void;
};

type State<T> = {
  items: T[];
  cursor: string | null;
  done: boolean;
  status: CursorListStatus;
  requestId?: string;
};

const emptyState = <T>(): State<T> => ({ items: [], cursor: null, done: false, status: "idle" });

function initialState<T>(initial: Options<T>["initial"]): State<T> {
  if (!initial) return emptyState();
  const done = initial.page.cursor === null;
  return { items: initial.items, cursor: initial.page.cursor, done, status: done ? "end" : "idle" };
}

function scrollParent(node: Element): Element | null {
  for (let el = node.parentElement; el; el = el.parentElement) {
    const { overflowY } = getComputedStyle(el);
    if (overflowY === "auto" || overflowY === "scroll") return el;
  }
  return null;
}

/** The rows after one more page: rows the list already has (same id) are dropped. */
function appendPage<T>(base: State<T>, data: T[], next: string | null, getId: (item: T) => string): State<T> {
  const known = new Set(base.items.map(getId));
  const added = data.filter((item) => !known.has(getId(item)));
  const done = next === null || (added.length === 0 && next === base.cursor);
  return { items: [...base.items, ...added], cursor: next, done, status: done ? "end" : "idle" };
}

/** The state after fetching the page that follows `base`; a failure keeps the rows and records the request id. */
async function fetchNext<T>(
  fetchPage: FetchPage<T>,
  base: State<T>,
  call: { limit: number; q: string; signal: AbortSignal; getId: (item: T) => string },
): Promise<State<T>> {
  try {
    const result = await fetchPage(base.cursor, call.limit, call.q, call.signal);
    return appendPage(base, result.data, result.page.cursor, call.getId);
  } catch (err) {
    return { ...base, status: "error", requestId: err instanceof ApiError ? err.requestId : undefined };
  }
}

/** Debounced copy of `value`: the list refetches only once typing pauses. */
function useDebounced(value: string): string {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    if (value === debounced) return;
    const timer = setTimeout(() => setDebounced(value), LIST_SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [value, debounced]);
  return debounced;
}

/**
 * One IntersectionObserver on the end-of-list element. It only reports changes, so after a page lands with the
 * sentinel still in view (a short list) it is observed again to get a fresh report.
 */
function useSentinel(
  status: CursorListStatus,
  canLoad: () => boolean,
  loadMore: () => void,
  marginPx: number,
) {
  const observer = useRef<IntersectionObserver | null>(null);
  const node = useRef<Element | null>(null);
  useEffect(() => {
    if (status !== "idle" || !node.current || !observer.current) return;
    observer.current.unobserve(node.current);
    observer.current.observe(node.current);
  }, [status]);
  return useCallback(
    (target: Element | null) => {
      observer.current?.disconnect();
      observer.current = null;
      node.current = target;
      if (!target || typeof IntersectionObserver === "undefined") return;
      observer.current = new IntersectionObserver(
        (entries) => {
          if (entries.some((e) => e.isIntersecting) && canLoad()) loadMore();
        },
        { root: scrollParent(target), rootMargin: `0px 0px ${marginPx}px 0px` },
      );
      observer.current.observe(target);
    },
    [canLoad, loadMore, marginPx],
  );
}

/**
 * Aborts the request in flight on unmount. Also runs in React Strict Mode's simulated unmount: a first load cut
 * short there must be asked for again on the remount, otherwise the list would sit on its skeleton for good.
 */
function useAbortOnUnmount<T>(
  abortRef: MutableRefObject<AbortController | null>,
  started: MutableRefObject<boolean>,
  live: MutableRefObject<{ state: State<T> }>,
  setState: Dispatch<SetStateAction<State<T>>>,
) {
  useEffect(
    () => () => {
      if (!abortRef.current) return;
      abortRef.current.abort();
      abortRef.current = null;
      if (live.current.state.items.length === 0) started.current = false;
      else setState((s) => (["loadingMore", "refreshing"].includes(s.status) ? { ...s, status: "idle" } : s));
    },
    // The refs and the setter are stable.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );
}

function loadingStatus(fresh: boolean, hasLoaded: boolean): CursorListStatus {
  if (!fresh) return "loadingMore";
  return hasLoaded ? "refreshing" : "loading";
}

function usePageLoader<T>(
  live: MutableRefObject<{ fetchPage: FetchPage<T>; getId: (item: T) => string; state: State<T>; q: string }>,
  abortRef: MutableRefObject<AbortController | null>,
  loadedRef: MutableRefObject<boolean>,
  retryFreshRef: MutableRefObject<boolean>,
  setState: Dispatch<SetStateAction<State<T>>>,
  limit: number,
) {
  return useCallback(
    async (fresh: boolean) => {
      const base = fresh ? emptyState<T>() : live.current.state;
      if (!fresh && (base.done || abortRef.current !== null)) return;
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      retryFreshRef.current = fresh;
      setState({
        ...live.current.state,
        status: loadingStatus(fresh, loadedRef.current),
      });
      const { fetchPage: fetcher, getId: idOf, q: text } = live.current;
      const next = await fetchNext(fetcher, base, { limit, q: text, signal: controller.signal, getId: idOf });
      if (controller.signal.aborted || abortRef.current !== controller) return;
      abortRef.current = null;
      if (next.status !== "error") loadedRef.current = true;
      setState(
        next.status === "error"
          ? { ...live.current.state, status: "error", requestId: next.requestId }
          : next,
      );
    },
    [limit, live, abortRef, loadedRef, retryFreshRef, setState],
  );
}

/**
 * Infinite list over a cursor API. One request in flight; a duplicate row (same id) is dropped; a newer `q`
 * aborts the stale request. A failed page keeps the rows already loaded and `retry` repeats that page.
 */
export function useCursorList<T>(fetchPage: FetchPage<T>, options: Options<T>): CursorList<T> {
  const { limit, q = "", initial, getId, enabled = true, loadMarginPx = LIST_LOAD_MARGIN_PX } = options;
  const normalizedQ = q.trim();
  const debouncedQ = useDebounced(normalizedQ);
  const [state, setState] = useState<State<T>>(() => initialState(initial));
  const live = useRef({ fetchPage, getId, state, q: normalizedQ });
  const abortRef = useRef<AbortController | null>(null);
  const started = useRef(Boolean(initial));
  const loadedRef = useRef(Boolean(initial));
  const retryFreshRef = useRef(false);
  useEffect(() => {
    live.current = { fetchPage, getId, state, q: live.current.q };
  });

  const load = usePageLoader(live, abortRef, loadedRef, retryFreshRef, setState, limit);

  // A new query restarts from page one; the first mount fetches unless the server handed over a page.
  useEffect(() => {
    if (!enabled || (started.current && live.current.q === debouncedQ)) return;
    started.current = true;
    live.current.q = debouncedQ;
    void load(true);
  }, [debouncedQ, enabled, load]);

  useAbortOnUnmount(abortRef, started, live, setState);

  const loadMore = useCallback(() => void load(false), [load]);
  const retry = useCallback(() => void load(retryFreshRef.current), [load]);
  const reset = useCallback(() => void load(true), [load]);
  const canLoad = useCallback(() => !live.current.state.done && live.current.state.status === "idle", []);
  const sentinelRef = useSentinel(state.status, canLoad, loadMore, loadMarginPx);

  return {
    items: state.items,
    status: state.status,
    requestId: state.requestId,
    hasMore: !state.done,
    loadMore,
    retry,
    reset,
    sentinelRef,
  };
}
