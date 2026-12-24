"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { setAgentSources } from "@/features/tools/api";
import type { Locale } from "@/i18n/config";
import { fieldErrorsOf, type FieldError } from "@/lib/api/field-errors";
import type { AgentToolSources } from "@/lib/core/types";
import type { AgentSource } from "./tool-source";
import { useNotify } from "@/lib/useNotify";
import { LIST_SEARCH_DEBOUNCE_MS } from "@/lib/pagination";
import { previewSourceOptions, type SourcePreview } from "./source-options";

export type SaveToolSources = (sourceIds: string[]) => Promise<AgentToolSources>;

type SourceCount = Pick<AgentSource, "sourceId" | "toolCount" | "disabled">;

/** One whole-set draft survives changes to the page of source metadata. */
function useSourceDraft(apps: SourceCount[], initial: AgentToolSources) {
  const [received, setReceived] = useState(initial);
  const [baseline, setBaseline] = useState(initial);
  const [sourceIds, setSourceIds] = useState(initial.sourceIds);
  const [saving, setSaving] = useState(false);
  const [fields, setFields] = useState<FieldError[]>([]);
  const savingRef = useRef(false);
  const dirty =
    sourceIds.length !== baseline.sourceIds.length ||
    sourceIds.some((id) => !baseline.sourceIds.includes(id));
  const toolCount = baseline.toolCount;
  const canSave = dirty && toolCount <= baseline.maxTools && !saving;
  if (received !== initial && !dirty && !saving) {
    setReceived(initial);
    setBaseline(initial);
    setSourceIds(initial.sourceIds);
  }

  function toggle(id: string) {
    if (savingRef.current || !apps.some((app) => app.sourceId === id && !app.disabled)) return;
    setFields([]);
    setSourceIds((current) =>
      current.includes(id) ? current.filter((source) => source !== id) : [...current, id],
    );
  }
  function discard() {
    if (savingRef.current) return;
    setSourceIds(baseline.sourceIds);
    setFields([]);
  }
  function accept(stored: AgentToolSources) {
    setBaseline(stored);
    setSourceIds(stored.sourceIds);
  }
  return {
    sourceIds,
    /** What core has stored; a row whose draft differs is an unsaved change. */
    savedIds: baseline.sourceIds,
    toolCount,
    maxTools: baseline.maxTools,
    dirty,
    saving,
    canSave,
    fields,
    toggle,
    discard,
    accept,
    savingRef,
    setSaving,
    setFields,
  };
}

function useDraftBudget(
  orgId: string,
  agentId: string,
  draft: ReturnType<typeof useSourceDraft>,
  locale: Locale,
) {
  const [preview, setPreview] = useState<{ key: string; value: SourcePreview }>();
  const draftKey = JSON.stringify(draft.sourceIds);
  useEffect(() => {
    if (!draft.dirty) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      void previewSourceOptions(orgId, agentId, JSON.parse(draftKey) as string[], locale, controller.signal)
        .then((value) => {
          if (!controller.signal.aborted) setPreview({ key: draftKey, value });
        })
        .catch(() => {
          if (!controller.signal.aborted) setPreview(undefined);
        });
    }, LIST_SEARCH_DEBOUNCE_MS);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [orgId, agentId, draftKey, draft.dirty, locale]);
  return draft.dirty && preview?.key === draftKey
    ? preview.value
    : { toolCount: draft.toolCount, maxTools: draft.maxTools };
}

export function useAgentToolSources(
  orgId: string,
  agentId: string,
  apps: SourceCount[],
  initial: AgentToolSources,
  save?: SaveToolSources,
) {
  const locale = useLocale() as Locale;
  const t = useTranslations("agents");
  const router = useRouter();
  const notify = useNotify();
  const draft = useSourceDraft(apps, initial);
  const budget = useDraftBudget(orgId, agentId, draft, locale);
  const canSave = draft.dirty && budget.toolCount <= budget.maxTools && !draft.saving;
  const { savingRef, setSaving, setFields, sourceIds } = draft;
  async function persist() {
    if (savingRef.current || !canSave) return false;
    savingRef.current = true;
    setSaving(true);
    setFields([]);
    try {
      const stored = await (save ? save(sourceIds) : setAgentSources(orgId, agentId, sourceIds, locale));
      draft.accept(stored);
      notify.success(t("toolsSaved"));
      router.refresh();
      return true;
    } catch (error) {
      setFields(fieldErrorsOf(error));
      notify.error(error);
      return false;
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  }
  return { ...draft, toolCount: budget.toolCount, maxTools: budget.maxTools, canSave, persist };
}
