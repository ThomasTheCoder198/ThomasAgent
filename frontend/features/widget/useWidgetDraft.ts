"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState } from "react";

import type { Locale } from "@/i18n/config";
import type { Widget, WidgetInput } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import { putWidget } from "./api";
import {
  fieldsOf,
  inputOf,
  isValid,
  problemsOf,
  sameFields,
  serverErrorsOf,
  type FieldKey,
  type ServerErrors,
  type WidgetFields,
} from "./draft";
import { WIDGET_MAX_ORIGINS } from "./contract";

export type WidgetDraft = ReturnType<typeof useWidgetDraft>;

const NO_SERVER_ERRORS: ServerErrors = { fields: new Set() };

/** Editing a field retires core's complaint about it. A row index points into the list that was sent, so any list edit retires it. */
function withoutComplaints(current: ServerErrors, touched: FieldKey[]): ServerErrors {
  return {
    fields: new Set([...current.fields].filter((f) => !touched.includes(f))),
    originIndex: touched.includes("origins") ? undefined : current.originIndex,
  };
}

/** A rotation answers the whole widget; only the key and what derives from it join the baseline. */
const withKeyOf = (current: Widget, next: Widget): Widget => ({
  ...current,
  publicKey: next.publicKey,
  embedSnippet: next.embedSnippet,
});

type Outcome = { stored: Widget } | { errors: ServerErrors };

/** One PUT with its toast and refresh; the draft decides what the outcome means for its fields. */
function useSaveWidget(orgId: string, agentId: string) {
  const t = useTranslations("widget");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const notify = useNotify();
  const [saving, setSaving] = useState(false);

  async function persist(input: WidgetInput): Promise<Outcome> {
    setSaving(true);
    try {
      const stored = await putWidget(orgId, agentId, input, locale);
      notify.success(t("saved"));
      router.refresh();
      return { stored };
    } catch (err) {
      notify.error(err);
      return { errors: serverErrorsOf(err) };
    } finally {
      setSaving(false);
    }
  }
  return { saving, persist };
}

/**
 * The settings being edited. `saved` is the baseline core last answered; a key rotation replaces only the key
 * and snippet in it, so rotating never wipes what the operator is typing.
 */
export function useWidgetDraft(orgId: string, agentId: string, initial: Widget) {
  const { saving, persist } = useSaveWidget(orgId, agentId);
  const [saved, setSaved] = useState(initial);
  const [fields, setFields] = useState<WidgetFields>(() => fieldsOf(initial));
  const [serverErrors, setServerErrors] = useState<ServerErrors>(NO_SERVER_ERRORS);

  const problems = problemsOf(fields);
  const valid = isValid(problems);

  function edit(patch: Partial<WidgetFields>, touched: FieldKey[] = []) {
    setFields((current) => ({ ...current, ...patch }));
    setServerErrors((current) => withoutComplaints(current, touched));
  }

  /** Switching off along with the last origin: a widget nobody may embed cannot be live. */
  const setOrigins = (origins: string[]) =>
    edit({ origins, enabled: origins.length === 0 ? false : fields.enabled }, ["origins"]);

  async function save() {
    if (!valid || saving) return;
    const outcome = await persist(inputOf(fields));
    if ("errors" in outcome) return setServerErrors(outcome.errors);
    setSaved(outcome.stored);
    setFields(fieldsOf(outcome.stored));
    setServerErrors(NO_SERVER_ERRORS);
  }

  return {
    saved,
    fields,
    problems,
    serverErrors,
    dirty: !sameFields(fields, fieldsOf(saved)),
    valid,
    saving,
    canAddOrigin: fields.origins.length < WIDGET_MAX_ORIGINS,
    edit,
    setOrigins,
    save,
    discard: () => {
      setFields(fieldsOf(saved));
      setServerErrors(NO_SERVER_ERRORS);
    },
    adoptKey: (next: Widget) => setSaved((current) => withKeyOf(current, next)),
  };
}
