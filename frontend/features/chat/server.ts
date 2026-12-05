import "server-only";

import {
  PROVIDER_PATHS,
  REGISTRY_PATHS,
  type Model,
  type ModelChoice,
  type Provider,
} from "@/features/registry/types";
import { ORG_ROLE_PATHS } from "@/features/settings/contract";
import { serverFetchOptional as optional, serverFetchPage } from "@/lib/api/server";
import { collectCursorPages, cursorPath, PAGE_SIZE, pageQuery } from "@/lib/pagination";
import type { OrgModelRole } from "@/lib/core/types";
import { isMemberAccess, type Access } from "@/lib/permissions/access";

import { MEMBER_MODEL_CHOICE } from "./model-choice";
import { CHAT_PATHS, type ConversationDetail, type ConversationSummary } from "./contract";

const DEFAULT_CHAT_ROLE = "chat.default";

export function listRecents(orgId: string): Promise<ConversationSummary[]> {
  return optional(CHAT_PATHS.conversations(orgId), []);
}

/** null when the org has no such conversation; another org's id answers not-found too (R1). */
export async function getConversation(orgId: string, id: string): Promise<ConversationDetail | null> {
  const path = CHAT_PATHS.conversation(orgId, id);
  const detail = await optional<ConversationDetail | null>(path, null);
  if (!detail) return null;
  const messages = await collectCursorPages<ConversationDetail["messages"][number]>((cursor) =>
    serverFetchPage(cursorPath(`${path}/messages`, cursor, PAGE_SIZE.recents)),
  );
  return { ...detail, messages: messages.reverse() };
}

/** Models per request while looking for one by id, and how many pages that may take (200 x 10). */
const RESOLVE_PAGE_LIMIT = 200;
const RESOLVE_MAX_PAGES = 10;
const CHAT_CAPABILITY = "chat";

/**
 * Chat models, followed by cursor until `stopAt` shows up (or every page is read when it is undefined). Core has no
 * GET /models/{id}, so a model outside the first page can only be found by paging, as Settings does.
 */
export async function loadChatModels(stopAt?: string | readonly string[]): Promise<Model[]> {
  const wanted = stopAt === undefined ? undefined : typeof stopAt === "string" ? [stopAt] : stopAt;
  const models: Model[] = [];
  let cursor: string | null = null;
  for (let page = 0; page < RESOLVE_MAX_PAGES; page++) {
    const query = `${pageQuery(RESOLVE_PAGE_LIMIT, cursor)}&capability=${CHAT_CAPABILITY}`;
    const result: Awaited<ReturnType<typeof serverFetchPage<Model[]>>> = await serverFetchPage<Model[]>(
      `${REGISTRY_PATHS.models}?${query}`,
    );
    models.push(...result.data);
    cursor = result.page.cursor;
    if (cursor === null || (wanted !== undefined && wanted.every((id) => models.some((m) => m.id === id))))
      break;
  }
  return models;
}

/**
 * What the composer starts from: the org's effective `chat.default` (its override, else the platform's) resolved to
 * a model, the provider names, and whether any chat model exists. The picker pages the full list itself (FB-6 D1).
 */
export async function getModelChoice(
  orgId: string,
  agentModelIds: readonly string[] = [],
  access?: Access,
): Promise<ModelChoice> {
  // Models, providers and roles are platform data: a member chooses no model (D11) and never requests them.
  if (access && isMemberAccess(access)) return MEMBER_MODEL_CHOICE;
  const [roles, providers, first] = await Promise.all([
    optional<OrgModelRole[]>(ORG_ROLE_PATHS.roles(orgId), []),
    optional<Provider[]>(PROVIDER_PATHS.providers, []),
    optional<Model[]>(`${REGISTRY_PATHS.models}?${pageQuery(1, null)}&capability=${CHAT_CAPABILITY}`, []),
  ]);
  // No fallback to the first listed model: it may lack tools, and it is not the operator's choice. Unset means
  // the composer asks for an explicit pick (Codex review #8).
  const effective = roles.find((r) => r.role === DEFAULT_CHAT_ROLE)?.effectiveModelId ?? undefined;
  // The models Agents pin come along, so the chip can name an Agent's override instead of "choose a model" (FB-20).
  const wanted = [...new Set([...(effective ? [effective] : []), ...agentModelIds])];
  const resolved =
    wanted.length > 0 ? (await loadChatModels(wanted)).filter((m) => wanted.includes(m.id)) : [];
  return {
    models: resolved,
    defaultModelId: effective,
    providerNames: Object.fromEntries(providers.map((p) => [p.id, p.name])),
    hasModels: first.length > 0,
  };
}
