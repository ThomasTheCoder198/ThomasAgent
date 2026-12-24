/**
 * The chat contract between the web and core (contracts/openapi/core.v1.yaml, tag Chat).
 * Wire types are aliases of the generated ones in `lib/core/types.ts`; this file adds only paths, constants and
 * the AI SDK message typing. Messages follow AI SDK UI v7 (`UIMessage`, `x-vercel-ai-ui-message-stream: v1`),
 * spec §7.2. Every path is org-scoped (index R1).
 */
import type { UIMessage } from "ai";

import type { ToolLine } from "@/components/lines";
import { NEW_CHAT_ROUTE } from "@/features/orgs/contract";
import type {
  ChatRequest,
  ChatScope as ChatScopeWire,
  CitationLocator as CitationLocatorWire,
  CitationRegenerated as CitationRegeneratedWire,
  ConversationDetail as ConversationDetailWire,
  ConversationSummary as ConversationSummaryWire,
  RunUsage as RunUsageWire,
} from "@/lib/core/types";

const enc = encodeURIComponent;
const org = (orgId: string) => `/api/v1/orgs/${enc(orgId)}`;

export const CHAT_PATHS = {
  chat: (orgId: string) => `${org(orgId)}/chat`,
  steer: (orgId: string, runId: string) => `${org(orgId)}/runs/${enc(runId)}/steer`,
  stop: (orgId: string, runId: string) => `${org(orgId)}/runs/${enc(runId)}/stop`,
  conversations: (orgId: string) => `${org(orgId)}/conversations`,
  conversation: (orgId: string, id: string) => `${org(orgId)}/conversations/${enc(id)}`,
} as const;

/** The web route of one conversation (not core's API path). */
export const conversationRoute = (id: string) => `${NEW_CHAT_ROUTE}/${enc(id)}`;

/** Namespace our runtime uses inside AI SDK `providerMetadata`; `toolMetadata` is unnamespaced (M2b Q5, the mock). */
export const METADATA_NS = "thomas";

/** The KB tools core gives every Agent (ragx manifest); the run line draws them with richer stations. */
export const KB_TOOL_NAMES = ["kb_search", "kb_outline", "kb_read_section", "kb_list_documents"] as const;
export const KB_TOOLS = {
  search: "kb_search",
  readSection: "kb_read_section",
  outline: "kb_outline",
  listDocuments: "kb_list_documents",
} as const;

/** M5: searches the conversation's large attachments; its results have the `kb_search` shape (R6). */
export const ATTACHMENT_SEARCH_TOOL = "attachment_search";

/** A citation marker in answer text: `[n]` or `[n.k]` (block k of source n, R10); group 1 is n, group 2 k. */
export const CITATION_MARKER = /\[(\d+)(?:\.(\d+))?\]/g;

/** `source-document` ids are `S{n}`: core numbers sources run-wide (index R10, ruling C2-4). */
export const SOURCE_ID_PATTERN = /^S(\d+)$/;

/** PW-2c3: how often a conversation whose latest run is still running elsewhere is read again (`chat.runningPollMs`). */
export const RUNNING_POLL_INTERVAL_MS = 3000;

/** Mirror core's caps (index Global Constraints) so the composer refuses early; core stays the authority. */
export const MESSAGE_MAX_RUNES = 8000;
export const STEER_MAX_RUNES = 2000;

/**
 * `approval.reason` on a tool part. `alwaysAllow` is what the browser sends with an approval (index R3, OD-3); the rest
 * are what core writes when it closes a pending approval itself (R4, R5).
 */
export const APPROVAL_REASON = {
  alwaysAllow: "always-allow",
  expired: "expired",
  stopped: "stopped",
  superseded: "superseded",
} as const;

/**
 * Why an approval sign no longer takes an answer. `denied` is the owner's own "no"; the others are core closing it
 * (expiry, Stop, a newer message), and `interrupted` is a decision whose continuation never finished.
 */
export type ClosedReason = "denied" | "expired" | "stopped" | "superseded" | "interrupted";

/** Run statuses after which no continuation is coming for an approval that was already answered. */
export const SETTLED_RUN_STATUSES = ["failed", "cancelled", "completed"] as const;

/** Carried on every tool part (`toolMetadata`, unnamespaced): which line it runs on and how it is signed. */
export type ToolMeta = {
  line: ToolLine;
  /** The name plate: a KB name, an MCP server, a Composio toolkit or an App. */
  source: string;
  /** Present once the tool finished. */
  durationMs?: number;
};

/** `providerMetadata.thomas` on a finished reasoning part. */
export type ReasoningMeta = { durationMs: number };

export type CitationLocator = CitationLocatorWire;

export type RunUsage = RunUsageWire;
/** M6 measure 4: the answer written once more after flags; the original text stays whole. */
export type CitationRegenerated = CitationRegeneratedWire;
export type CitationFlag = { sourceId: string; claim: string; probability: number };

type ChatDataTypes = {
  /** Core-localized display text and machine identity; older stored parts can lack the key. */
  status: { label: string; key?: string };
  usage: RunUsage;
  /** O1: older turns were summarized before this run. */
  compaction: { summarizedTurns: number };
  /** O4: claims whose cited evidence may not support them. */
  citations: { flags: CitationFlag[] };
  /** M6 measure 4: the same answer written again after the citation check flagged claims. */
  "citation-regenerated": CitationRegenerated;
  /** R17: an instruction the operator sent while the run streamed. */
  steer: { text: string };
};

type ChatMetadata = { runId?: string };

export type ChatMessage = UIMessage<ChatMetadata, ChatDataTypes>;
export type ChatPart = ChatMessage["parts"][number];

export type ConversationSummary = ConversationSummaryWire;
export type ChatScope = ChatScopeWire;
/** The wire detail carries messages as free-form JSON; they are AI SDK messages in exactly the stored shape. */
export type ConversationDetail = Omit<ConversationDetailWire, "messages"> & { messages: ChatMessage[] };

/** The body our transport sends: only the newest message; core rebuilds history itself (spec §7.1). */
export type ChatRequestBody = Omit<ChatRequest, "message"> & { message: ChatMessage };
