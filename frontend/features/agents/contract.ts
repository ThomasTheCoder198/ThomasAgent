/**
 * Core's Agents API (contracts/openapi/core.v1.yaml, tag Agents), org-scoped (R1). An Agent has exactly one
 * Knowledge Base. The KB tools always run automatically; App and MCP tool policies are set on the Tools page.
 */
import { DEFAULT_CHAT_ROLE, type Role } from "@/features/registry/types";
import type { Agent } from "@/lib/core/types";

const enc = encodeURIComponent;

export const AGENT_PATHS = {
  agents: (orgId: string) => `/api/v1/orgs/${enc(orgId)}/agents`,
  agent: (orgId: string, id: string) => `/api/v1/orgs/${enc(orgId)}/agents/${enc(id)}`,
} as const;

/** Mirror the DB CHECKs (index migration) so the form refuses early; core stays the authority. */
export const AGENT_NAME_MAX = 80;
export const AGENT_DESCRIPTION_MAX = 280;
export const AGENT_INSTRUCTIONS_MAX = 8000;

/** Roles an Agent may override; embedding and rerank belong to ragx, decision to the org (O6). */
export const agentRoles = ["chat.default", "chat.fast", "vision"] as const satisfies readonly Role[];
export type AgentRole = (typeof agentRoles)[number];

/** How an Agent reads attached images (core R8); the values are the contract enum, the order is the control's. */
export const ATTACHMENT_POLICIES = ["auto", "native_when_supported", "always_extract"] as const;
export type AttachmentPolicy = (typeof ATTACHMENT_POLICIES)[number];
export const DEFAULT_ATTACHMENT_POLICY: AttachmentPolicy = "auto";

/** A list row: the Agent plus the display name of the model its `chat.default` resolves to. */
type AgentRow = { agent: Agent; chatModel: string };

export const AGENTS_ROUTE = "/agents";
export const agentPage = (id: string) => `${AGENTS_ROUTE}/${enc(id)}`;

/** What a row needs to name the model an Agent chats with: the chat models by id and the role's default. */
export type ChatModelNames = { names: Record<string, string>; defaultModelId: string | undefined };

/** The model the Agent's own `chat.default` override pins, if it has one. */
export const chatModelOverride = (agent: Agent): string | undefined =>
  (agent.modelOverrides as Record<string, string | undefined> | undefined)?.[DEFAULT_CHAT_ROLE];

export function toAgentRow(agent: Agent, models: ChatModelNames): AgentRow {
  const id = chatModelOverride(agent) ?? models.defaultModelId;
  return { agent, chatModel: (id && models.names[id]) || "" };
}

/**
 * Rows per page in each source group of the Tools tab. A selection list, not a Tools index: ten keeps a group within
 * one desktop viewport while 50+ servers stay a handful of pages (design note 2026-11-12).
 */
export const AGENT_SOURCES_PAGE_SIZE = 10;
/** Shared by real rows, skeletons and the page-height reservation. */
export const AGENT_SOURCE_ROW_MIN_HEIGHT_PX = 64;
/** Search and the scope filter appear once the sources no longer fit one page of a group. */
export const AGENT_SOURCES_FILTER_MIN = AGENT_SOURCES_PAGE_SIZE;
/** Scopes of the source filter: every source, the ones on for this Agent (draft), the ones that need a look. */
export const AGENT_SOURCE_SCOPES = ["all", "on", "attention"] as const;
export type AgentSourceScope = (typeof AGENT_SOURCE_SCOPES)[number];
