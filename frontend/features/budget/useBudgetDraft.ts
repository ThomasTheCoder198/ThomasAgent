"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState } from "react";

import type { Locale } from "@/i18n/config";
import type { BudgetStatus } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { updateBudget } from "./api";
import { BUDGET_MIN_USD } from "./contract";
import { validateUsd, type UsdProblem, type UsdResult } from "./usd-input";
import { rejectedBudgetFields } from "./validation-fields";

const CAP_BOUNDS = { min: BUDGET_MIN_USD };

type Fields = { daily: string; run: string };
export type BudgetDraft = ReturnType<typeof useBudgetDraft>;

const fieldsOf = (status: BudgetStatus): Fields => ({
  daily: String(status.dailyUsd),
  run: String(status.runUsd),
});

const sameFields = (a: Fields, b: Fields) => a.daily === b.daily && a.run === b.run;

/**
 * A field is changed unless it still reads as the saved cap, as typed or as a number ("5.0" is not an edit of 5).
 * Core remains the authority for the configurable upper bound.
 */
const isChanged = (raw: string, result: UsdResult, saved: number) =>
  raw !== String(saved) && !(result.ok && result.value === saved);

const problemOf = (result: UsdResult): UsdProblem | undefined => (result.ok ? undefined : result.problem);

const parse = (fields: Fields | null) => ({
  daily: validateUsd(fields?.daily ?? "", CAP_BOUNDS),
  run: validateUsd(fields?.run ?? "", CAP_BOUNDS),
});
type Parsed = ReturnType<typeof parse>;

const isDirty = (saved: BudgetStatus | null, fields: Fields | null, parsed: Parsed) =>
  saved !== null &&
  fields !== null &&
  (isChanged(fields.daily, parsed.daily, saved.dailyUsd) || isChanged(fields.run, parsed.run, saved.runUsd));

/**
 * The saved status and the text in the two fields. Fresh server data replaces both baseline and fields only while
 * nothing is unsaved: a role save refreshes the page too, and it must not wipe a cap the operator is still typing.
 */
function useCapFields(status: BudgetStatus | null) {
  const [saved, setSaved] = useState(status);
  const [seen, setSeen] = useState(status);
  const [fields, setFields] = useState<Fields | null>(status && fieldsOf(status));

  if (status !== seen) {
    setSeen(status);
    const untouched = !saved || !fields || sameFields(fieldsOf(saved), fields);
    setSaved(status);
    if (status && untouched) setFields(fieldsOf(status));
  }

  return {
    saved,
    fields,
    setFields,
    /** What core answered to a save: the new baseline, shown as typed. */
    adopt: (next: BudgetStatus) => {
      setSaved(next);
      setFields(fieldsOf(next));
    },
  };
}

/**
 * The two caps being edited in the Budget guard row. It lives beside the page's role draft, not inside the row, so
 * both feed the one sticky Save bar.
 */
export function useBudgetDraft(status: BudgetStatus | null) {
  const t = useTranslations("budget");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const { saved, fields, setFields, adopt } = useCapFields(status);
  const [saving, setSaving] = useState(false);
  const [serverErrors, setServerErrors] = useState<Partial<Record<"daily" | "run", boolean>>>({});

  const { daily, run } = parse(fields);
  const valid = daily.ok && run.ok;

  async function save() {
    if (!daily.ok || !run.ok) return;
    setSaving(true);
    try {
      adopt(await updateBudget({ dailyUsd: daily.value, runUsd: run.value }, locale));
      setServerErrors({});
      notify.success(t("saved"));
      router.refresh();
    } catch (err) {
      const rejected = rejectedBudgetFields(err);
      if (rejected.size > 0) setServerErrors(Object.fromEntries([...rejected].map((field) => [field, true])));
      notify.error(err);
    } finally {
      setSaving(false);
    }
  }

  return {
    values: fields ?? { daily: "", run: "" },
    errors: {
      daily: problemOf(daily) ?? (serverErrors.daily ? "serverRejected" : undefined),
      run: problemOf(run) ?? (serverErrors.run ? "serverRejected" : undefined),
    },
    dirty: isDirty(saved, fields, { daily, run }),
    valid,
    saving,
    setDaily: (next: string) => {
      setServerErrors((current) => ({ ...current, daily: false }));
      setFields((f) => f && { ...f, daily: next });
    },
    setRun: (next: string) => {
      setServerErrors((current) => ({ ...current, run: false }));
      setFields((f) => f && { ...f, run: next });
    },
    save,
    discard: () => {
      setServerErrors({});
      if (saved) setFields(fieldsOf(saved));
    },
  };
}
