"use client";

import { useChat } from "@ai-sdk/react";
import { lastAssistantMessageIsCompleteWithApprovalResponses } from "ai";
import { useLocale } from "next-intl";
import { useMemo } from "react";

import { budgetRefusalOf } from "@/features/budget/refusal";
import type { Locale } from "@/i18n/config";

import type { ChatMessage } from "./contract";
import { toStreamError } from "./stream-error";
import { createChatTransport } from "./transport";
import type { useRunState } from "./useRunRecord";

type Options = {
  orgId: string;
  chatId: string;
  initialMessages: ChatMessage[];
  run: ReturnType<typeof useRunState>;
  onError: (error: unknown) => void;
};

/** AI SDK `useChat` on core's chat stream; every failure becomes one catalog `ApiError` for the notice and the toast. */
export function useChatStream({ orgId, chatId, initialMessages, run, onError }: Options) {
  const locale = useLocale() as Locale;
  const { transport, requestId } = useMemo(() => createChatTransport(orgId, locale), [orgId, locale]);
  const chat = useChat<ChatMessage>({
    id: chatId,
    messages: initialMessages,
    transport,
    sendAutomaticallyWhen: lastAssistantMessageIsCompleteWithApprovalResponses,
    // One handler covers a dropped stream, a streamed `error` part (Q9) and a failed resume after an approval: all end
    // in `status: "error"`, where the thread also shows the notice with its retry.
    onError: (err) => {
      const failure = toStreamError(err, locale, requestId());
      run.setStreamError(failure);
      // A refusal over the daily cap has its own notice with the way forward; a toast would say it twice (D1).
      if (!budgetRefusalOf(failure)) onError(failure);
    },
  });
  const busy = chat.status === "submitted" || chat.status === "streaming";
  return { chat, requestId, busy };
}
