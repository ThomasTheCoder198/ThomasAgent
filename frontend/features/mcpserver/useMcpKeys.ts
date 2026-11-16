"use client";

import { useState } from "react";

import { useRemote, type Remote } from "@/features/widget/visitors/useConversations";
import type { McpKey } from "@/lib/core/types";

import { listMcpKeys } from "./api";

export type McpKeys = { items: McpKey[]; endpointUrl: string; serverEnabled: boolean };

export type McpKeysState = Remote<McpKeys>;

/** Changes the operator made on top of one loaded list; they belong to that load, so a reload makes them fall away. */
type Overlay = { base: McpKeys; changed: ReadonlyMap<string, McpKey>; added: readonly McpKey[] };

/** Every page of the Agent's keys (an Agent has a small, capped number), with the endpoint from the first. */
async function loadAll(orgId: string, agentId: string, locale: Parameters<typeof listMcpKeys>[2]) {
  const first = await listMcpKeys(orgId, agentId, locale);
  const items = [...first.items];
  const seen = new Set<string>();
  let cursor = first.nextCursor;
  while (cursor && !seen.has(cursor)) {
    seen.add(cursor);
    const page = await listMcpKeys(orgId, agentId, locale, cursor);
    items.push(...page.items);
    cursor = page.nextCursor;
  }
  return { items, endpointUrl: first.endpointUrl, serverEnabled: first.serverEnabled };
}

/** The Agent's MCP keys: loaded once, then kept current from what create, edit and revoke return. */
export function useMcpKeys(orgId: string, agentId: string) {
  const remote = useRemote((locale) => loadAll(orgId, agentId, locale), `${orgId}/${agentId}`);
  const [overlay, setOverlay] = useState<Overlay | null>(null);

  const state: McpKeysState =
    remote.state.status === "ready"
      ? { status: "ready", data: viewOf(remote.state.data, overlay) }
      : remote.state;

  function adopt(key: McpKey, isNew: boolean) {
    if (remote.state.status !== "ready") return;
    const base = remote.state.data;
    setOverlay((current) => {
      const own = current?.base === base ? current : { base, changed: new Map<string, McpKey>(), added: [] };
      return isNew
        ? { ...own, added: [key, ...own.added] }
        : { ...own, changed: new Map(own.changed).set(key.id, key) };
    });
  }

  return {
    state,
    reload: remote.reload,
    added: (key: McpKey) => adopt(key, true),
    changed: (key: McpKey) => adopt(key, false),
  };
}

function viewOf(data: McpKeys, overlay: Overlay | null): McpKeys {
  if (overlay?.base !== data) return data;
  const items = [...overlay.added, ...data.items].map((key) => overlay.changed.get(key.id) ?? key);
  return { ...data, items };
}
