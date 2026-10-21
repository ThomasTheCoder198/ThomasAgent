import type { Locale } from "@/i18n/config";
import { apiFetch } from "@/lib/api/client";
import type { RunStopAccepted, SteerRequest } from "@/lib/core/types";

import { CHAT_PATHS, type ConversationDetail } from "./contract";

/** R17: queue an instruction for the running run; core answers 202, or RUN_NOT_ACTIVE / STEER_QUEUE_FULL. */
export async function steerRun(orgId: string, runId: string, text: string, locale: Locale): Promise<void> {
  const body: SteerRequest = { text };
  await apiFetch<unknown>(CHAT_PATHS.steer(orgId, runId), {
    method: "POST",
    body: JSON.stringify(body),
    locale,
  });
}

/** PW-2c3: ask core to stop the run before the stream is aborted; idempotent, 404 `NOT_FOUND` for an unknown run. */
export function stopRun(orgId: string, runId: string, locale: Locale): Promise<RunStopAccepted> {
  return apiFetch<RunStopAccepted>(CHAT_PATHS.stop(orgId, runId), { method: "POST", locale });
}

/** The stored conversation again: used to pick up an answer that finished somewhere else or past a dropped stream. */
export function fetchConversation(
  orgId: string,
  chatId: string,
  locale: Locale,
): Promise<ConversationDetail> {
  return apiFetch<ConversationDetail>(CHAT_PATHS.conversation(orgId, chatId), { locale });
}
