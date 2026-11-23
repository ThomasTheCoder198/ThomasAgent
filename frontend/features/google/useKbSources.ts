"use client";

import { useLocale } from "next-intl";
import { useCallback, useEffect, useRef, useState } from "react";

import type { Locale } from "@/i18n/config";

import { listKbSources } from "./api";
import { SOURCE_POLL_MAX_MS, SOURCE_POLL_MS, type KbSource } from "./contract";

export type SourcesState =
  { status: "loading" } | { status: "error"; error: unknown } | { status: "ready"; sources: KbSource[] };

const anySyncing = (state: SourcesState) =>
  state.status === "ready" && state.sources.some((s) => s.status === "syncing");

/**
 * The KB's Google sources. While any row syncs the list is read again every `SOURCE_POLL_MS`, for at most
 * `SOURCE_POLL_MAX_MS` after the last change that started it (the KB file list polls the same way).
 */
export function useKbSources(orgId: string, kbId: string) {
  const locale = useLocale() as Locale;
  const [state, setState] = useState<SourcesState>({ status: "loading" });
  const [version, setVersion] = useState(0);
  const pollUntil = useRef(0);

  useEffect(() => {
    let live = true;
    listKbSources(orgId, kbId, locale).then(
      (sources) => live && setState({ status: "ready", sources }),
      (error: unknown) => live && setState({ status: "error", error }),
    );
    return () => {
      live = false;
    };
  }, [orgId, kbId, locale, version]);

  const syncing = anySyncing(state);
  useEffect(() => {
    if (!syncing) return;
    pollUntil.current ||= Date.now() + SOURCE_POLL_MAX_MS;
    if (Date.now() >= pollUntil.current) return;
    const timer = setTimeout(() => setVersion((v) => v + 1), SOURCE_POLL_MS);
    return () => clearTimeout(timer);
  }, [syncing, state]);

  const reload = useCallback(() => {
    setState({ status: "loading" });
    setVersion((v) => v + 1);
  }, []);

  /** A row changed here (added, synced, removed): show it at once and give polling a fresh window. */
  const change = useCallback((next: (sources: KbSource[]) => KbSource[]) => {
    setState((current) =>
      current.status === "ready" ? { status: "ready", sources: next(current.sources) } : current,
    );
    pollUntil.current = 0;
  }, []);

  return { state, reload, change };
}

export type KbSources = ReturnType<typeof useKbSources>;
