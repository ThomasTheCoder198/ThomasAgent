import "server-only";

import {
  DEFAULT_CHAT_ROLE,
  PROVIDER_PATHS,
  REGISTRY_PATHS,
  type Model,
  type ModelChoice,
  type Provider,
} from "@/features/registry/types";
import { loadModelsUntil } from "@/features/registry/server";
import { ORG_ROLE_PATHS } from "@/features/settings/contract";
import { serverFetchOptional as optional, serverFetchPage } from "@/lib/api/server";
import { collectCursorPages, cursorPath, PAGE_SIZE, pageQuery } from "@/lib/pagination";
import type { OrgModelRole } from "@/lib/core/types";
import { isMemberAccess, type Access } from "@/lib/permissions/access";

import { MEMBER_MODEL_CHOICE } from "./model-choice";
import { CHAT_PATHS, type ConversationDetail } from "./contract";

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

const CHAT_CAPABILITY = "chat";
const CHAT_FILTER = `&capability=${CHAT_CAPABILITY}`;

/** Chat models, followed by cursor until every id in `wanted` shows up (every page when omitted). */
export const loadChatModels = (wanted?: readonly string[]) => loadModelsUntil(wanted, CHAT_FILTER);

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
    optional<Model[]>(`${REGISTRY_PATHS.models}?${pageQuery(1, null)}${CHAT_FILTER}`, []),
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
