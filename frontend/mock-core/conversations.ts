import { randomUUID } from "node:crypto";

import { createUIMessageStream, readUIMessageStream, type UIMessageStreamWriter } from "ai";

import type { ChatMessage, ConversationDetail, ConversationSummary } from "../features/chat/contract.ts";
import { scopeOfAgent } from "../features/chat/scope.ts";
import type { RunSummary } from "../lib/core/types.ts";
import { listAgentsOf } from "./agents.ts";
import { runPhaseOne, runPhaseTwo } from "./chat/script.ts";
import { RunClock } from "./chat/writer.ts";
import { can } from "../lib/permissions/set.ts";
import { owner, type Actor } from "./auth.ts";
import { refundScript } from "./fixtures/refund-policy.ts";

/** In-memory conversation store, per org; it resets whenever the fake core restarts. */
const HOUR_MS = 3_600_000;
const SEEDED_RUN = "R-0142";

type Stored = ConversationDetail & { lines: string[]; updatedAt: string };

/** A second member of every org, so a viewer can open a conversation somebody else created (read-only). */
export const colleague = { id: randomUUID(), displayName: "Mock colleague" };
const COLLEAGUE_SEED = "c-dong-nghiep";

/** Every mock conversation is a platform chat created by the mock owner, as core reports it (`source`, `createdBy`). */
const SOURCE_PLATFORM = "platform" as const;
const ownerAsCreator = { userId: owner.id, displayName: owner.displayName };
const colleagueAsCreator = { userId: colleague.id, displayName: colleague.displayName };

/** Who is asking. The list has no `owner` parameter: the actor's permissions scope it. No viewer (a test, a script) sees everything. */
export type Viewer = { actor: Actor };

/** The admin and a holder of `conversations.read` in this org read other people's conversations (rbac §6.2). */
function readsOthers(actor: Actor, orgId: string): boolean {
  if (actor.kind === "platform_admin") return true;
  const held = actor.memberships.find((m) => m.orgId === orgId)?.permissions ?? [];
  return can(held, "conversations.read");
}

/**
 * Core's one rule for the list and for a read by id: the viewer's own conversations, plus (with the permission) every
 * other one except the admin's, which no member sees. Without the permission the list is just shorter, never refused.
 */
function visibleTo(viewer: Viewer | undefined, orgId: string, createdBy: Stored["createdBy"]): boolean {
  if (!viewer) return true;
  if (createdBy?.userId === viewer.actor.user.id) return true;
  return readsOthers(viewer.actor, orgId) && createdBy?.userId !== owner.id;
}

const stores = new Map<string, Map<string, Stored>>();

function hoursAgo(hours: number) {
  return new Date(Date.now() - hours * HOUR_MS).toISOString();
}

function userMessage(id: string, text: string): ChatMessage {
  return { id, role: "user", parts: [{ type: "text", text }] };
}

async function collect(
  run: (writer: UIMessageStreamWriter<ChatMessage>) => Promise<unknown>,
  start?: ChatMessage,
): Promise<ChatMessage> {
  const stream = createUIMessageStream<ChatMessage>({
    execute: ({ writer }) => run(writer).then(() => undefined),
  });
  let last = start;
  for await (const message of readUIMessageStream<ChatMessage>({ message: start, stream })) last = message;
  if (!last) throw new Error("scripted run produced no message");
  return last;
}

/** Builds the finished refund conversation by replaying the same script the live mock streams, approved. */
async function seededRefundMessages(): Promise<ChatMessage[]> {
  const instant = 0;
  const clock = new RunClock(instant);
  const asked = await collect((w) => runPhaseOne(w, clock, SEEDED_RUN));
  const approved: ChatMessage = {
    ...asked,
    parts: asked.parts.map((part) =>
      part.type === "dynamic-tool" && part.state === "approval-requested"
        ? { ...part, state: "approval-responded", approval: { ...part.approval, approved: true } }
        : part,
    ),
  };
  const done = await collect(
    (w) => runPhaseTwo(w, clock, SEEDED_RUN, true, { callId: `${SEEDED_RUN}-linear` }),
    approved,
  );
  return [userMessage(`${SEEDED_RUN}-u`, refundScript.question), done];
}

/** Replayed once at start-up; every org's seeded refund conversation shares these messages. */
const refundMessages = await seededRefundMessages();

const seedTitles: Array<{ id: string; title: string; lines: string[]; hours: number }> = [
  { id: "c-hoan-tien-2026", title: "Chính sách hoàn tiền 2026", lines: ["kb", "mcp"], hours: 1 },
  { id: "c-ncc-a-b", title: "So sánh hợp đồng NCC A và B", lines: ["kb"], hours: 5 },
  { id: "c-email-tuan-39", title: "Tổng hợp email khách tuần 39", lines: ["cmp"], hours: 26 },
  { id: "c-doanh-thu-q3", title: "Doanh thu Q3 theo kênh — Sheet", lines: ["kb", "cmp"], hours: 30 },
  { id: "c-pr-128", title: "Review PR #128 ingest worker", lines: ["mcp"], hours: 52 },
  { id: "c-hop-phap-che", title: "Lịch họp với đội pháp chế", lines: ["cmp"], hours: 75 },
  { id: "c-rrf-rerank", title: "Giải thích RRF vs rerank", lines: [], hours: 98 },
  { id: COLLEAGUE_SEED, title: "Câu hỏi về quy trình duyệt hợp đồng", lines: ["kb"], hours: 2 },
];

/** Seeded on first read per org, bound to the org's first Agent; with no Agent there is no seed. */
function storeOf(orgId: string): Map<string, Stored> {
  const existing = stores.get(orgId);
  if (existing) return existing;
  const store = new Map<string, Stored>();
  const agent = listAgentsOf(orgId)[0];
  if (agent) {
    for (const { id, title, lines, hours } of seedTitles) {
      const isRefund = id === "c-hoan-tien-2026";
      store.set(id, {
        id,
        title,
        agentId: agent.id,
        source: SOURCE_PLATFORM,
        createdBy: id === COLLEAGUE_SEED ? colleagueAsCreator : ownerAsCreator,
        lines,
        updatedAt: hoursAgo(hours),
        scope: scopeOfAgent(agent),
        messages: isRefund ? refundMessages : [userMessage(`${id}-u`, title)],
        lastRun: isRefund ? { id: SEEDED_RUN, status: "completed", errorCode: "", requestId: "" } : null,
      });
    }
  }
  stores.set(orgId, store);
  return store;
}

/** `POST /__mock/reset`: forget every org's conversations; they reseed on the next read. */
export function resetConversations() {
  stores.clear();
}

export function listConversations(orgId: string, viewer?: Viewer): ConversationSummary[] {
  return [...storeOf(orgId).values()]
    .filter((c) => visibleTo(viewer, orgId, c.createdBy))
    .map(({ id, title, agentId, lines, updatedAt, source, createdBy }) => ({
      id,
      title,
      agentId,
      lines,
      updatedAt,
      source,
      createdBy,
    }))
    .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
}

/** With a viewer, a member gets `undefined` for the admin's conversations (core answers `CONVERSATION_NOT_FOUND`). */
export function getConversation(orgId: string, id: string, viewer?: Viewer): ConversationDetail | undefined {
  const found = storeOf(orgId).get(id);
  if (!found || !visibleTo(viewer, orgId, found.createdBy)) return undefined;
  const { id: foundId, title, agentId, source, createdBy, scope, messages, lastRun } = found;
  return { id: foundId, title, agentId, source, createdBy, scope, messages, lastRun };
}

/**
 * Core's closing paths for a parked run (index R4, R5): a new message supersedes the approvals it waits on, Stop
 * cancels them. The parts become `output-denied` with the reason, and the parked run ends with `status`.
 */
export function closePendingApprovals(
  orgId: string,
  id: string,
  reason: "superseded" | "stopped" | "expired",
  status: RunSummary["status"],
) {
  const found = storeOf(orgId).get(id);
  if (!found) return;
  found.messages = found.messages.map((message) => ({
    ...message,
    parts: message.parts.map((part) =>
      part.type === "dynamic-tool" && part.state === "approval-requested"
        ? {
            ...part,
            state: "output-denied" as const,
            approval: { ...part.approval, approved: false as const, reason },
          }
        : part,
    ),
  }));
  if (found.lastRun?.status === "awaiting_approval") found.lastRun = { ...found.lastRun, status };
}

/** Whether a decision names an approval that can still be answered: still open, already settled, or never seen. */
export function approvalStateOf(
  orgId: string,
  id: string,
  messageId: string,
  approvalId: string,
): "open" | "closed" | "missing" {
  const message = storeOf(orgId)
    .get(id)
    ?.messages.find((m) => m.id === messageId);
  const part = message?.parts.find((p) => p.type === "dynamic-tool" && p.approval?.id === approvalId);
  if (part?.type !== "dynamic-tool") return "missing";
  return part.state === "approval-requested" ? "open" : "closed";
}

const TITLE_LIMIT = 60;

function titleOf(messages: ChatMessage[], fallback: string): string {
  const firstText = messages.flatMap((m) => m.parts).find((p) => p.type === "text");
  return firstText?.type === "text" ? firstText.text.slice(0, TITLE_LIMIT) : fallback;
}

type StoredConversation = NonNullable<ReturnType<ReturnType<typeof storeOf>["get"]>>;

/** What a saved conversation keeps from the one it replaces: its title, source and creator. */
function identityOf(
  existing: StoredConversation | undefined,
  messages: ChatMessage[],
  id: string,
  creator: Stored["createdBy"],
) {
  return {
    title: existing?.title ?? titleOf(messages, id),
    source: existing?.source ?? SOURCE_PLATFORM,
    createdBy: existing?.createdBy ?? creator,
  };
}

/** ...and its scope and last run. */
function carriedOver(
  existing: StoredConversation | undefined,
  agent: AgentOfStore,
  lastRun: RunSummary | null,
) {
  return { scope: existing?.scope ?? scopeOfAgent(agent), lastRun: lastRun ?? existing?.lastRun ?? null };
}

type AgentOfStore = NonNullable<ReturnType<typeof listAgentsOf>[number]>;

export function saveConversation(
  orgId: string,
  id: string,
  agentId: string,
  messages: ChatMessage[],
  lastRun: RunSummary | null = null,
  creator: Stored["createdBy"] = ownerAsCreator,
) {
  const store = storeOf(orgId);
  const existing = store.get(id);
  const agent = listAgentsOf(orgId).find((a) => a.id === (existing?.agentId ?? agentId));
  if (!agent) return;
  store.set(id, {
    id,
    agentId: agent.id,
    lines: ["kb"],
    updatedAt: new Date().toISOString(),
    messages,
    ...identityOf(existing, messages, id, creator),
    ...carriedOver(existing, agent, lastRun),
  });
}

/** The creator a conversation saved by this request's actor carries. */
export function creatorOf(actor: Actor): NonNullable<Stored["createdBy"]> {
  return { userId: actor.user.id, displayName: actor.user.displayName };
}

/** Core lets only the creator write to a conversation, whoever else may read it (rbac §6.2). */
export function writableBy(orgId: string, id: string, actor: Actor): boolean {
  const existing = storeOf(orgId).get(id);
  return !existing || existing.createdBy?.userId === actor.user.id;
}

/** Core's `OwnerOr(conversations.delete)`: the creator, or a holder of the permission in this org (the admin holds all). */
export function deletableBy(orgId: string, id: string, actor: Actor): boolean {
  const existing = storeOf(orgId).get(id);
  if (!existing) return true;
  if (existing.createdBy?.userId === actor.user.id) return true;
  if (actor.kind === "platform_admin") return true;
  const held = actor.memberships.find((m) => m.orgId === orgId)?.permissions ?? [];
  return can(held, "conversations.delete");
}

/** Returns whether a conversation was there to delete. */
export function deleteConversation(orgId: string, id: string): boolean {
  return storeOf(orgId).delete(id);
}
