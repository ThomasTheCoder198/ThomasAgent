"use client";

import type { FileUIPart } from "ai";
import { useMemo, useState } from "react";

import type { ModelChoice } from "@/features/registry/types";
import type { RunSummary } from "@/lib/core/types";
import { useNotify } from "@/lib/useNotify";

import type { ChatMessage } from "./contract";
import { runNoticeOf } from "./run-notice";
import { isAwaitingApproval, toRunView, type RunView } from "./run-view";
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
  /** Agent id -> its own `chat.default` override, for Agents that have one; the composer shows it before the org default. */
  agentModels?: Record<string, string>;
  conversationPath: string;
};

/**
 * How the thread's latest run ended, as far as this tab knows: core's record, else a failure this tab's own stream saw.
 * Only the last assistant message belongs to that run; an answered approval in it whose run is over has no
 * continuation coming, which the view shows as interrupted.
 */
function settledStatusOf(run: ReturnType<typeof useRunState>): RunSummary["status"] | undefined {
  return run.lastRun?.status ?? (run.streamError ? "failed" : undefined);
}

function useRunViews(messages: ChatMessage[], lastRunStatus: RunSummary["status"] | undefined) {
  return useMemo(() => {
    const last = messages.at(-1);
    return new Map<string, RunView>(
      messages.map((m) => [
        m.id,
        toRunView(m, { lastRunStatus: m === last ? lastRunStatus : undefined, historical: m !== last }),
      ]),
    );
  }, [messages, lastRunStatus]);
}

function useSessionViews(messages: ChatMessage[], run: ReturnType<typeof useRunState>, busy: boolean) {
  const lastRunStatus = settledStatusOf(run);
  const views = useRunViews(messages, lastRunStatus);
  const notice = runNoticeOf({ lastRun: run.lastRun, streamError: run.streamError, busy });
  const lastAssistant = messages.findLast((m) => m.role === "assistant");
  // Sending a new question cancels a parked approval, so the composer keeps that consequence visible.
  const approvalPending =
    !busy &&
    (notice?.kind === "awaitingApproval" ||
      (lastAssistant !== undefined && isAwaitingApproval(views.get(lastAssistant.id)?.stations ?? [])));
  return { lastRunStatus, views, notice, approvalPending };
}

/**
 * Model precedence (FB-20): an explicit pick > the Agent's override > the org/platform role. Only the pick goes to
 * core; the other two are resolved there and merely displayed here, so sending the displayed default would pin the
 * role's model over the Agent's own.
 */
function useModelSelection(
  modelChoice: ModelChoice,
  agentModels: Record<string, string> | undefined,
  agentId: string | undefined,
) {
  const [picked, setModelId] = useState<string | undefined>(undefined);
  const override = agentId === undefined ? undefined : agentModels?.[agentId];
  return { picked, setModelId, modelId: picked ?? override ?? modelChoice.defaultModelId };
}

const pickRefusal = ({ budget, refusal }: ReturnType<typeof useBudgetRefusal>) => ({ budget, refusal });

/** AI SDK `useChat` wired to core's stream, plus the model choice, Stop, Steer, the approval answer and W7's notices. */
export function useChatSession({
  orgId,
  agentId,
  chatId,
  initialMessages,
  initialRun,
  modelChoice,
  agentModels,
  conversationPath,
}: Options) {
  const { error: onError } = useNotify();
  const { modelId, picked, setModelId } = useModelSelection(modelChoice, agentModels, agentId);
  const run = useRunState(initialRun);
  const { chat, requestId, busy } = useChatStream({ orgId, chatId, initialMessages, run, onError });
  useRunSync({ orgId, chatId, busy, run, setMessages: chat.setMessages });
  // agentId only matters on the first send of a new conversation; core ignores it for a stored one (R12).
  const send = { modelId: picked, agentId };
  const actions = useChatActions({ chat, run, send, conversationPath, onError });
  const refusal = useBudgetRefusal({ orgId, chatId, run, setMessages: chat.setMessages });
  const viewState = useSessionViews(chat.messages, run, busy);
  const controls = useRunControls({
    orgId,
    busy,
    approvalPending: viewState.approvalPending,
    messages: chat.messages,
    setMessages: chat.setMessages,
    abort: chat.stop,
    requestId,
    run,
    onError,
  });

  return {
    messages: chat.messages,
    status: chat.status,
    busy,
    ...viewState,
    modelId,
    setModelId,
    ...actions,
    send: (text: string, files?: FileUIPart[]) => {
      refusal.remember(text);
      actions.send(text, files);
    },
    retry: () => {
      refusal.remember("");
      actions.retry();
    },
    ...controls,
    /** D1: `budget` waits for the raise; `refusal` (budget or attachments) gives the draft back to the composer. */
    ...pickRefusal(refusal),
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
