/** Runtime status keys that describe missing evidence, rather than temporary progress. */
export const SOURCE_UNAVAILABLE = ["mcp_unavailable", "composio_unavailable"] as const;
export type SourceUnavailable = (typeof SOURCE_UNAVAILABLE)[number];

export function isSourceUnavailable(key: string | undefined): key is SourceUnavailable {
  return SOURCE_UNAVAILABLE.some((candidate) => candidate === key);
}
