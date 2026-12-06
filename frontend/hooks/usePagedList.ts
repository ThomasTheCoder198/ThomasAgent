"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import type { FetchPage, PageMeta } from "@/lib/pagination";

/** One page of a paged source; `next` is the cursor of the following page, null on the last. */
export type PageSlice<T> = { items: T[]; next: string | null };
/** A source of pages by cursor; the cursor is opaque to the list. */
export type PageSource<T> = (cursor: string | null, signal: AbortSignal) => Promise<PageSlice<T>>;

/** Adapter for a list endpoint (`fetchPage`) with a fixed page size and search text. */
export function cursorSource<T>(fetchPage: FetchPage<T>, limit: number, q = ""): PageSource<T> {
  return async (cursor, signal) => {
    const { data, page }: { data: T[]; page: PageMeta } = await fetchPage(cursor, limit, q, signal);
    return { items: data, next: page.cursor };
  };
}

/** Adapter for an array that arrived whole: the cursor is the stringified offset, internal to this adapter. */
export function arraySource<T>(items: readonly T[], limit: number): PageSource<T> {
  return async (cursor) => {
    const start = cursor ? Number(cursor) : 0;
    const end = start + limit;
    return { items: items.slice(start, end), next: end < items.length ? String(end) : null };
  };
}

export type PagedList<T> = {
  items: T[];
  /** 1-based number of the page on screen. */
  page: number;
  loading: boolean;
  /** A first answer (or failure) has arrived. Until then there is nothing to keep on screen but a skeleton. */
  settled: boolean;
  failed: boolean;
  canPrev: boolean;
  canNext: boolean;
  next: () => void;
  prev: () => void;
  retry: () => void;
};

type Op = "init" | "push" | "pop";
type Target = { cursor: string | null; op: Op };
type View<T> = { items: T[]; next: string | null };
/** How the last request for `key` ended; a request without an outcome yet is loading. */
type Outcome = { key: string; failed: boolean };

/** The page before the one on screen is the second from the top of the stack. */
const PREVIOUS_FROM_TOP = 2;

type Setters<T> = {
  setView: (view: View<T>) => void;
  setStack: (update: (s: (string | null)[]) => (string | null)[]) => void;
  setOutcome: (outcome: Outcome) => void;
};

/**
 * Requests `target`'s page. The request starts in a microtask: React Strict Mode mounts, cleans up and mounts again
 * in one synchronous pass, so the first effect is cancelled before it sends anything (no aborted twin request).
 */
function usePageRequest<T>(
  sourceRef: { current: PageSource<T> },
  target: Target,
  key: string,
  { setView, setStack, setOutcome }: Setters<T>,
) {
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const run = async () => {
      try {
        const slice = await sourceRef.current(target.cursor, signal);
        if (signal.aborted) return;
        setView(slice);
        setStack((s) =>
          target.op === "push" ? [...s, target.cursor] : target.op === "pop" ? s.slice(0, -1) : [null],
        );
        setOutcome({ key, failed: false });
      } catch {
        if (signal.aborted) return;
        // Rows kept while a new search loaded belong to the old search; a failed answer must not leave them up.
        if (target.op === "init") setView({ items: [], next: null });
        setOutcome({ key, failed: true });
      }
    };
    queueMicrotask(() => {
      if (!signal.aborted) void run();
    });
    return () => controller.abort();
  }, [target, key, sourceRef, setView, setStack, setOutcome]);
}

/**
 * Page mode over a cursor stack: `stack[i]` is the cursor that produced page i + 1, so Prev pops and Next pushes
 * the cursor the current page handed out. The stack only changes once the requested page has arrived, so a failed
 * page keeps the one on screen and `retry` asks for the same page again.
 */
export function usePagedList<T>(source: PageSource<T>, resetKey = ""): PagedList<T> {
  const [stack, setStack] = useState<(string | null)[]>([null]);
  const [view, setView] = useState<View<T>>({ items: [], next: null });
  const [target, setTarget] = useState<Target>({ cursor: null, op: "init" });
  const [attempt, setAttempt] = useState(0);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const sourceRef = useRef(source);
  useEffect(() => {
    sourceRef.current = source;
  });
  const key = `${target.op}:${target.cursor ?? ""}:${attempt}`;

  // A new `resetKey` (the search text changed) goes back to the first page but keeps the rows on screen until the
  // answer arrives, so a search never remounts the list or flashes a skeleton over it.
  const [seenReset, setSeenReset] = useState(resetKey);
  if (seenReset !== resetKey) {
    setSeenReset(resetKey);
    setTarget({ cursor: null, op: "init" });
    setAttempt((n) => n + 1);
  }

  usePageRequest(sourceRef, target, key, { setView, setStack, setOutcome });

  const loading = outcome?.key !== key;
  const next = useCallback(() => {
    if (view.next !== null && !loading) setTarget({ cursor: view.next, op: "push" });
  }, [view.next, loading]);
  const prev = useCallback(() => {
    if (stack.length > 1 && !loading) {
      setTarget({ cursor: stack[stack.length - PREVIOUS_FROM_TOP] ?? null, op: "pop" });
    }
  }, [stack, loading]);
  const retry = useCallback(() => setAttempt((n) => n + 1), []);

  return {
    items: view.items,
    page: stack.length,
    loading,
    settled: outcome !== null,
    failed: !loading && outcome.failed,
    canPrev: stack.length > 1,
    canNext: view.next !== null,
    next,
    prev,
    retry,
  };
}
