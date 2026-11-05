"use client";

import { useLocale } from "next-intl";
import { useEffect, useState } from "react";

import { TOOLS_PATHS } from "@/features/tools/contract";
import type { Locale } from "@/i18n/config";
import { apiFetch, ApiError } from "@/lib/api/client";
import type { AgentToolSources } from "@/lib/core/types";
import { describeError, type ErrorNotice } from "@/lib/notify";

export type ToolCount = number | ErrorNotice | undefined;

/**
 * Share the Agent Tools tab's authoritative app-channel total across KB, Apps, MCP and future sources.
 * A failed load is a background problem, not an action: it comes back as an error notice for the composer to show
 * inline, never as a toast on page load or tab focus.
 */
export function useAgentToolCount(orgId: string, agentId: string | undefined) {
  const locale = useLocale() as Locale;
  const [loaded, setLoaded] = useState<{
    orgId: string;
    agentId: string;
    count: ToolCount;
  }>();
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
          if (current && revision === startedAt)
            setLoaded({
              orgId,
              agentId,
              count: {
                ...describeError(error, locale),
                requestId: error instanceof ApiError ? error.requestId : undefined,
              },
            });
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
  }, [orgId, agentId, locale]);
  return loaded?.orgId === orgId && loaded.agentId === agentId ? loaded.count : undefined;
}
