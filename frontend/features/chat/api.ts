import { collectCursorPages, cursorPath, PAGE_SIZE } from "@/lib/pagination";
import type { Locale } from "@/i18n/config";
import { apiFetch, apiFetchPage, apiFetchStatus } from "@/lib/api/client";
import type { RunStopAccepted, SteerRequest } from "@/lib/core/types";

import { CHAT_PATHS, type ConversationDetail, type ConversationSummary } from "./contract";

/** R17: queue an instruction for the running run; core answers 202, or RUN_NOT_ACTIVE / STEER_QUEUE_FULL. */
export async function steerRun(orgId: string, runId: string, text: string, locale: Locale): Promise<void> {
  const body: SteerRequest = { text };
  await apiFetch<unknown>(CHAT_PATHS.steer(orgId, runId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
}

/** The accepted Stop with the id of the request that carried it, which a "handled elsewhere" notice quotes. */
export type StopAnswer = RunStopAccepted & { requestId?: string };

/**
 * PW-2c3: ask core to stop the run before the stream is aborted. Idempotent: a run that already ended answers 202 with
 * its stored status, not an error; 404 `NOT_FOUND` only for an unknown run.
 */
export async function stopRun(orgId: string, runId: string, locale: Locale): Promise<StopAnswer> {
  const { data, requestId } = await apiFetchStatus<RunStopAccepted>(CHAT_PATHS.stop(orgId, runId), {
    method: "POST",
    locale,
  });
  return { ...data, requestId };
}

/** The stored conversation again: used to pick up an answer that finished somewhere else or past a dropped stream. */
export async function fetchConversation(
  orgId: string,
  chatId: string,
  locale: Locale,
): Promise<ConversationDetail> {
  const path = CHAT_PATHS.conversation(orgId, chatId);
  const detail = await apiFetch<ConversationDetail>(path, { locale });
  const messages = await collectCursorPages<ConversationDetail["messages"][number]>((cursor) =>
    apiFetchPage(cursorPath(`${path}/messages`, cursor, PAGE_SIZE.recents), { locale }),
  );
  return { ...detail, messages: messages.reverse() };
}

/** The org's conversation list (the sidebar's Recent rows): the cheapest read of one conversation's stored title. */
export function fetchRecents(orgId: string, locale: Locale): Promise<ConversationSummary[]> {
  return apiFetch<ConversationSummary[]>(CHAT_PATHS.conversations(orgId), { locale });
}

/** Deletes the conversation and its messages for good; core answers 204, or 404 `CONVERSATION_NOT_FOUND`. */
export async function deleteConversation(orgId: string, chatId: string, locale: Locale): Promise<void> {
  await apiFetch<undefined>(CHAT_PATHS.conversation(orgId, chatId), { method: "DELETE", locale });
}
