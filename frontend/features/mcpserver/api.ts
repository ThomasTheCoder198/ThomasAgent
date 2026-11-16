import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage } from "@/lib/api/client";
import type { McpKey, McpKeyCreated, McpKeyInput, McpKeyList, McpKeyPatch } from "@/lib/core/types";

import { MCP_KEY_PATHS } from "./contract";

export type McpKeyPage = McpKeyList & { nextCursor: string | null };

/** One page of keys plus the Agent's endpoint and whether the platform listener is on. */
export const listMcpKeys = async (
  orgId: string,
  agentId: string,
  locale: Locale,
  cursor?: string,
): Promise<McpKeyPage> => {
  const { data, page } = await apiFetchPage<McpKeyList>(MCP_KEY_PATHS.keys(orgId, agentId, cursor), {
    locale,
  });
  return { ...data, nextCursor: page.cursor };
};

/** The only response that carries the secret. */
export const createMcpKey = (orgId: string, agentId: string, input: McpKeyInput, locale: Locale) =>
  apiFetch<McpKeyCreated>(MCP_KEY_PATHS.keys(orgId, agentId), {
    method: "POST",
    body: JSON.stringify(input),
    locale,
  });

export const updateMcpKey = (
  orgId: string,
  agentId: string,
  keyId: string,
  input: McpKeyPatch,
  locale: Locale,
) =>
  apiFetch<McpKey>(MCP_KEY_PATHS.key(orgId, agentId, keyId), {
    method: "PATCH",
    body: JSON.stringify(input),
    locale,
  });

/** The key stops working at once; revoking twice is harmless. */
export const revokeMcpKey = (orgId: string, agentId: string, keyId: string, locale: Locale) =>
  apiFetch<McpKey>(MCP_KEY_PATHS.revoke(orgId, agentId, keyId), { method: "POST", locale });
