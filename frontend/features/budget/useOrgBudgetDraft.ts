"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState } from "react";

import type { Locale } from "@/i18n/config";
import type { OrgBudgetStatus } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { updateOrgBudget } from "./api";
import { BUDGET_MIN_USD } from "./contract";
import { validateOptionalUsd, type OptionalUsdResult, type UsdProblem } from "./usd-input";
import { rejectedBudgetFields } from "./validation-fields";

const CAP_BOUNDS = { min: BUDGET_MIN_USD };

type Fields = { daily: string; run: string };
export type OrgBudgetDraft = ReturnType<typeof useOrgBudgetDraft>;

/** An empty field is "no cap": a cap that is null in the status shows as an empty input. */
const textOf = (cap: number | null) => (cap === null ? "" : String(cap));
const fieldsOf = (status: OrgBudgetStatus | null): Fields => ({
  daily: textOf(status?.dailyUsd ?? null),
  run: textOf(status?.runUsd ?? null),
});

/** A field is changed unless it still reads as the saved cap, as typed or as a number ("2.0" is not an edit of 2). */
const isChanged = (raw: string, result: OptionalUsdResult, saved: number | null) =>
  raw.trim() !== textOf(saved) && !(result.ok && result.value === saved);

const problemOf = (result: OptionalUsdResult): UsdProblem | undefined =>
  result.ok ? undefined : result.problem;

type Limits = { dailyUsd: number | null; runUsd: number | null };
type ServerErrors = Partial<Record<"daily" | "run", boolean>>;

/**
 * The saved status (the baseline) and the text in the two fields. Fresh server data replaces the fields only while
 * nothing is unsaved, as on the platform row; another org in the sidebar starts the fields over with that org's caps.
 */
function useOrgCapFields(orgId: string | null, status: OrgBudgetStatus | null) {
  const [seen, setSeen] = useState({ orgId, status });
  const [baseline, setBaseline] = useState(status);
  const [fields, setFields] = useState<Fields>(fieldsOf(status));
  const daily = validateOptionalUsd(fields.daily, CAP_BOUNDS);
  const run = validateOptionalUsd(fields.run, CAP_BOUNDS);
  const dirty =
    baseline !== null &&
    (isChanged(fields.daily, daily, baseline.dailyUsd) || isChanged(fields.run, run, baseline.runUsd));

  if (orgId !== seen.orgId || status !== seen.status) {
    setSeen({ orgId, status });
    setBaseline(status);
    if (orgId !== seen.orgId || !dirty) setFields(fieldsOf(status));
  }

  return {
    baseline,
    fields,
    setFields,
    parsed: { daily, run },
    dirty,
    /** What core answered to a write: the new baseline, shown as typed. */
    adopt: (next: OrgBudgetStatus) => {
      setBaseline(next);
      setFields(fieldsOf(next));
    },
  };
}

/** PUT the org's caps and report the outcome as a toast; `adopt` receives core's answer as the new baseline. */
function useOrgBudgetSend(
  orgId: string | null,
  adopt: (next: OrgBudgetStatus) => void,
  setServerErrors: (errors: ServerErrors) => void,
) {
  const t = useTranslations("budget");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const [pending, setPending] = useState<"save" | "clear" | null>(null);

  async function send(limits: Limits, kind: "save" | "clear") {
    if (!orgId) return;
    setPending(kind);
    try {
      adopt(await updateOrgBudget(orgId, limits, locale));
      setServerErrors({});
      notify.success(t(kind === "clear" ? "org.cleared" : "org.saved"));
      router.refresh();
    } catch (err) {
      const rejected = rejectedBudgetFields(err);
      if (rejected.size > 0) setServerErrors(Object.fromEntries([...rejected].map((field) => [field, true])));
      notify.error(err);
    } finally {
      setPending(null);
    }
  }

  return { pending, send };
}

/**
 * The org tab's two caps being edited (M6 6.2-5). Like the platform caps, the draft lives in the Settings page, not
 * in the row, so it feeds the one sticky Save bar and the "leave this tab?" prompt (.impeccable/surfaces/settings.md). Clearing
 * both caps is a direct action, like raising today's cap.
 */
export function useOrgBudgetDraft(orgId: string | null, status: OrgBudgetStatus | null) {
  const caps = useOrgCapFields(orgId, status);
  const [serverErrors, setServerErrors] = useState<ServerErrors>({});
  const { pending, send } = useOrgBudgetSend(orgId, caps.adopt, setServerErrors);
  const { daily, run } = caps.parsed;

  const edit = (field: keyof Fields, next: string) => {
    setServerErrors((current) => ({ ...current, [field]: false }));
    caps.setFields((f) => ({ ...f, [field]: next }));
  };

  return {
    values: caps.fields,
    errors: {
      daily: problemOf(daily) ?? (serverErrors.daily ? ("serverRejected" as const) : undefined),
      run: problemOf(run) ?? (serverErrors.run ? ("serverRejected" as const) : undefined),
    },
    dirty: caps.dirty,
    valid: daily.ok && run.ok,
    saving: pending === "save",
    clearing: pending === "clear",
    /** Clearing is offered while the org has a saved cap; it sends both as null. */
    hasSavedCap: caps.baseline !== null && (caps.baseline.dailyUsd !== null || caps.baseline.runUsd !== null),
    setDaily: (next: string) => edit("daily", next),
    setRun: (next: string) => edit("run", next),
    save: async () => {
      if (daily.ok && run.ok) await send({ dailyUsd: daily.value, runUsd: run.value }, "save");
    },
    clear: () => void send({ dailyUsd: null, runUsd: null }, "clear"),
    discard: () => {
      setServerErrors({});
      caps.setFields(fieldsOf(caps.baseline));
    },
  };
}
