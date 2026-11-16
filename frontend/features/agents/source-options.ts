import type { components } from "@/lib/core/api.gen";
import { apiFetch, apiFetchPageCounts } from "@/lib/api/client";
import type { Locale } from "@/i18n/config";
import { pageQuery } from "@/lib/pagination";
import { AGENT_PATHS, AGENT_SOURCES_PAGE_SIZE, type AgentSourceScope } from "./contract";
import type { SourceLine } from "./tool-source";

export type SourceOption = components["schemas"]["AgentSourceOption"];
export type SourceCounts = components["schemas"]["AgentSourceCounts"];
export type SourcePreview = components["schemas"]["AgentToolSourcesPreview"];

export const SOURCE_LINES: readonly SourceLine[] = ["app", "mcp", "cmp"];
export const EMPTY_SOURCE_COUNTS: SourceCounts = { all: 0, enabled: 0, attention: 0 };

export function getSourceOptions(
  orgId: string,
  agentId: string,
  line: SourceLine,
  q: string,
  scope: AgentSourceScope,
  cursor: string | null,
  locale: Locale,
  signal: AbortSignal,
) {
  const query = new URLSearchParams(pageQuery(AGENT_SOURCES_PAGE_SIZE, cursor, q));
  query.set("kind", line === "cmp" ? "composio" : line);
  query.set("scope", scope === "on" ? "enabled" : scope);
  return apiFetchPageCounts<SourceOption[], SourceCounts>(
    `${AGENT_PATHS.agent(orgId, agentId)}/source-options?${query}`,
    { locale, signal },
  );
}

export function previewSourceOptions(
  orgId: string,
  agentId: string,
  sourceIds: string[],
  locale: Locale,
  signal: AbortSignal,
) {
  return apiFetch<SourcePreview>(`${AGENT_PATHS.agent(orgId, agentId)}/tool-sources/preview`, {
    method: "POST",
    body: JSON.stringify({ sourceIds }),
    locale,
    signal,
  });
}
