"use client";

import { useMemo, useState } from "react";

import type { ModelChoice } from "@/features/registry/types";
import type { RunSummary } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import type { ChatMessage } from "./contract";
import { runNoticeOf } from "./run-notice";
import { toRunView, type RunView } from "./run-view";
import { useBudgetRefusal } from "./useBudgetRefusal";
import { useChatActions } from "./useChatActions";
import { useChatStream } from "./useChatStream";
import { useRunState, useRunSync } from "./useRunRecord";
import { useRunControls } from "./useRunControls";

type Options = {
  orgId: string;
  agentId: string | undefined;
  chatId: string;
  initialMessages: ChatMessage[];
  /** The stored conversation's latest run; null for a new chat or one that never ran. */
  initialRun: RunSummary | null;
  modelChoice: ModelChoice;
  conversationPath: string;
};

function useRunViews(messages: ChatMessage[]) {
  return useMemo(() => new Map<string, RunView>(messages.map((m) => [m.id, toRunView(m)])), [messages]);
}

/** AI SDK `useChat` wired to core's stream, plus the model choice, Stop, Steer, the approval answer and W7's notices. */
export function useChatSession({
  orgId,
  agentId,
  chatId,
  initialMessages,
  initialRun,
  modelChoice,
  conversationPath,
}: Options) {
  const { error: onError } = useNotify();
  const [modelId, setModelId] = useState(modelChoice.defaultModelId);
  const run = useRunState(initialRun);
  const { chat, requestId, busy } = useChatStream({ orgId, chatId, initialMessages, run, onError });
  useRunSync({ orgId, chatId, busy, run, setMessages: chat.setMessages });
  const abort = chat.stop;
  const controls = useRunControls({ orgId, busy, messages: chat.messages, abort, requestId, run, onError });
  // agentId only matters on the first send of a new conversation; core ignores it for a stored one (R12).
  const send = { modelId, agentId };
  const actions = useChatActions({ chat, run, send, conversationPath, onError });
  const refusal = useBudgetRefusal({ orgId, chatId, run, setMessages: chat.setMessages });
  const views = useRunViews(chat.messages);

  return {
    messages: chat.messages,
    status: chat.status,
    busy,
    views,
    modelId,
    setModelId,
    ...actions,
    send: (text: string) => {
      refusal.remember(text);
      actions.send(text);
    },
    retry: () => {
      refusal.remember("");
      actions.retry();
    },
    ...controls,
    /** D1: set while the last send was refused for today's cap; the composer waits for the raise. */
    budget: refusal.budget,
    notice: runNoticeOf({ lastRun: run.lastRun, streamError: run.streamError, busy }),
  };
}

/** Fraction of the model's context window the last finished run's input used (O1, R18). */
export function contextRatio(
  view: RunView | undefined,
  modelChoice: ModelChoice,
  modelId: string | undefined,
): number {
  const window = view?.contextWindow ?? modelChoice.models.find((m) => m.id === modelId)?.contextWindow ?? 0;
  if (!view?.usage || window <= 0) return 0;
  return view.usage.inputTokens / window;
}
