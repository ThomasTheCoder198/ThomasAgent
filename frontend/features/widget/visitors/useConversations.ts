"use client";

import { useLocale } from "next-intl";
import { useEffect, useRef, useState } from "react";

import type { Locale } from "@/i18n/config";
import { ApiError } from "@/lib/api/client";

export type Remote<T> =
  | { status: "loading" }
  | { status: "failed"; message: string; requestId?: string }
  | { status: "ready"; data: T };

type Outcome<T> = { token: string; value: Exclude<Remote<T>, { status: "loading" }> };

/**
 * Loads again when `key`, the locale or a retry changes. Loading is derived (no outcome for the current token yet),
 * so no state is set in the effect body, and a stale answer is dropped.
 */
export function useRemote<T>(load: (locale: Locale) => Promise<T>, key: string) {
  const locale = useLocale() as Locale;
  const [attempt, setAttempt] = useState(0);
  const [outcome, setOutcome] = useState<Outcome<T> | null>(null);
  const token = `${key}|${locale}|${attempt}`;
  // `key` already encodes every id `load` closes over, so the latest closure is read through a ref.
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });

  useEffect(() => {
    let live = true;
    loadRef.current(locale).then(
      (data) => {
        if (live) setOutcome({ token, value: { status: "ready", data } });
      },
      (err: unknown) => {
        if (!live) return;
        const e = err instanceof ApiError ? err : undefined;
        setOutcome({
          token,
          value: { status: "failed", message: e?.message ?? "", requestId: e?.requestId },
        });
      },
    );
    return () => {
      live = false;
    };
  }, [token, locale]);

  const state: Remote<T> = outcome?.token === token ? outcome.value : { status: "loading" };
  return { state, reload: () => setAttempt((n) => n + 1) };
}
