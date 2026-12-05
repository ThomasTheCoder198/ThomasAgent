"use client";

import { useLocale } from "next-intl";
import { useEffect, useState } from "react";

import type { Locale } from "@/i18n/config";
import { useIsPlatformAdmin } from "@/lib/permissions/useCan";

import { getBudget } from "./api";

/**
 * The per-run cap in force now, read when a run-cap notice shows. Core's stop carries no cap, and the notice is
 * rare, so the page does not load it for every chat. undefined while loading or when the read fails: the notice
 * then says the same thing without the figure. The budget is admin-only (D12): a member never requests it.
 */
export function useRunCap(): number | undefined {
  const locale = useLocale() as Locale;
  const isAdmin = useIsPlatformAdmin();
  const [cap, setCap] = useState<number>();
  useEffect(() => {
    if (!isAdmin) return;
    let current = true;
    getBudget(locale).then(
      (status) => current && setCap(status.runUsd),
      () => undefined,
    );
    return () => {
      current = false;
    };
  }, [locale, isAdmin]);
  return cap;
}
