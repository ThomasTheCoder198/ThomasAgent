"use client";

import { useLocale } from "next-intl";
import { useCallback, useEffect, useState } from "react";

import type { Locale } from "@/i18n/config";
import type { RunInspection } from "@/lib/core/types";

import { getInspection } from "./api";

export type InspectionState =
  | { status: "idle" }
  | { status: "loading" }
  | { status: "ready"; inspection: RunInspection }
  | { status: "updating"; inspection: RunInspection }
  | { status: "error"; error: unknown };

type Settled = {
  key: string;
  outcome: { ok: true; inspection: RunInspection } | { ok: false; error: unknown };
};

const FIRST_INSPECTION_POLL_DELAY_MS = 500;
const SECOND_INSPECTION_POLL_DELAY_MS = 1000;
const FINAL_INSPECTION_POLL_DELAY_MS = 2000;
const INSPECTION_POLL_DELAYS_MS = [
  FIRST_INSPECTION_POLL_DELAY_MS,
  SECOND_INSPECTION_POLL_DELAY_MS,
  FINAL_INSPECTION_POLL_DELAY_MS,
] as const;
const MAX_INSPECTION_POLL_ATTEMPTS = INSPECTION_POLL_DELAYS_MS.length;

function stateOf(active: boolean, key: string, settled: Settled | undefined): InspectionState {
  if (!active) return { status: "idle" };
  if (settled?.key !== key) return { status: "loading" };
  if (!settled.outcome.ok) return { status: "error", error: settled.outcome.error };
  if (settled.outcome.inspection.run.status === "running")
    return { status: "updating", inspection: settled.outcome.inspection };
  return { status: "ready", inspection: settled.outcome.inspection };
}

/**
 * Reads one run after streaming, then checks an open core run a few more times for its trailing steps. The active
 * flag follows the panel and tab, so timers and in-flight responses stop mattering when the Inspector is hidden.
 */
export function useInspection(orgId: string, runId: string | undefined, active: boolean) {
  const locale = useLocale() as Locale;
  const [manualAttempt, setManualAttempt] = useState(0);
  const [poll, setPoll] = useState({ identity: "", count: 0 });
  const [settled, setSettled] = useState<Settled | undefined>(undefined);
  const identity = `${orgId}/${runId ?? ""}/${locale}/${active ? "active" : "inactive"}`;
  const pollAttempt = poll.identity === identity ? poll.count : 0;
  const key = `${identity}/${manualAttempt}/${pollAttempt}`;
  const enabled = active && runId !== undefined;

  useEffect(() => {
    if (!active || runId === undefined) return;
    let live = true;
    getInspection(orgId, runId, locale)
      .then((inspection) => live && setSettled({ key, outcome: { ok: true, inspection } }))
      .catch((error: unknown) => live && setSettled({ key, outcome: { ok: false, error } }));
    return () => {
      live = false;
    };
  }, [active, orgId, runId, locale, key]);

  const inspection = settled?.key === key && settled.outcome.ok ? settled.outcome.inspection : undefined;

  useEffect(() => {
    if (!enabled || inspection?.run.status !== "running" || pollAttempt >= MAX_INSPECTION_POLL_ATTEMPTS)
      return;
    const timeout = setTimeout(
      () => setPoll({ identity, count: pollAttempt + 1 }),
      INSPECTION_POLL_DELAYS_MS[pollAttempt],
    );
    return () => clearTimeout(timeout);
  }, [enabled, identity, inspection, pollAttempt]);

  const reload = useCallback(() => {
    setPoll({ identity, count: 0 });
    setManualAttempt((n) => n + 1);
  }, [identity]);
  const state = stateOf(enabled, key, settled);
  return { state, reload };
}
