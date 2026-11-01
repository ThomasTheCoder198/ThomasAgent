"use client";

import { useLocale } from "next-intl";
import { useEffect, useState } from "react";

import { TOOLS_PATHS } from "@/features/tools/contract";
import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { AgentToolSources } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

/** Share the Agent Tools tab's app-channel count; source plates do not describe how many tools an App offers. */
export function useAgentToolCount(orgId: string, agentId: string | undefined) {
  const locale = useLocale() as Locale;
  const { error: onError } = useNotify();
  const [loaded, setLoaded] = useState<{ orgId: string; agentId: string; count: number }>();
  useEffect(() => {
    if (!agentId) return;
    let current = true;
    let revision = 0;
    const refresh = () => {
      const startedAt = ++revision;
      void apiFetch<AgentToolSources>(TOOLS_PATHS.agentSources(orgId, agentId), { locale }).then(
        (sources) => {
          if (current && revision === startedAt) setLoaded({ orgId, agentId, count: sources.toolCount });
        },
        (error: unknown) => {
          if (current && revision === startedAt) onError(error);
        },
      );
    };
    function refreshVisible() {
      if (document.visibilityState === "visible") refresh();
    }
    refresh();
    window.addEventListener("focus", refreshVisible);
    document.addEventListener("visibilitychange", refreshVisible);
    return () => {
      current = false;
      window.removeEventListener("focus", refreshVisible);
      document.removeEventListener("visibilitychange", refreshVisible);
    };
  }, [orgId, agentId, locale, onError]);
  return loaded?.orgId === orgId && loaded.agentId === agentId ? loaded.count : undefined;
}
