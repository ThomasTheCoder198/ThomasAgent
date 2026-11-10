"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";
import { setAgentSources } from "@/features/tools/api";
import { fieldErrors } from "@/features/tools/format";
import type { Locale } from "@/i18n/config";
import type { AgentToolSources } from "@/lib/core/types";
import type { AgentSource } from "./tool-source";
import { useNotify } from "@/lib/useNotify";

export type SaveToolSources = (sourceIds: string[]) => Promise<AgentToolSources>;

type SourceCount = Pick<AgentSource, "sourceId" | "toolCount" | "disabled">;

function previewCount(apps: SourceCount[], baseline: AgentToolSources, sourceIds: string[]) {
  return (
    baseline.toolCount +
    apps.reduce(
      (delta, app) =>
        delta +
        (Number(sourceIds.includes(app.sourceId)) - Number(baseline.sourceIds.includes(app.sourceId))) *
          app.toolCount,
      0,
    )
  );
}

/** The server baseline includes KB and unlisted sources; only known source deltas change the preview. */
function useSourceDraft(apps: SourceCount[], initial: AgentToolSources) {
  const [received, setReceived] = useState(initial);
  const [baseline, setBaseline] = useState(initial);
  const [sourceIds, setSourceIds] = useState(initial.sourceIds);
  const [saving, setSaving] = useState(false);
  const [fields, setFields] = useState<ReturnType<typeof fieldErrors>>([]);
  const savingRef = useRef(false);
  const dirty =
    sourceIds.length !== baseline.sourceIds.length ||
    sourceIds.some((id) => !baseline.sourceIds.includes(id));
  const toolCount = previewCount(apps, baseline, sourceIds);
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
  const { savingRef, canSave, setSaving, setFields, sourceIds } = draft;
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
      setFields(fieldErrors(error));
      notify.error(error);
      return false;
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  }
  return { ...draft, persist };
}
