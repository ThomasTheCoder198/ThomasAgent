"use client";

import type { UseChatHelpers } from "@ai-sdk/react";

import type { ApprovalDecision } from "./components/ApprovalSign";
import type { ChatMessage } from "./contract";
import { regenerateTarget, type ChatSendOptions } from "./transport";
import type { useRunState } from "./useRunRecord";

const ALWAYS_ALLOW_REASON = "always-allow";

type Options = {
  chat: UseChatHelpers<ChatMessage>;
  run: ReturnType<typeof useRunState>;
  /** Sent with every request: the model choice and, for a new chat, its Agent (R12). */
  send: ChatSendOptions;
  conversationPath: string;
  onError: (error: unknown) => void;
};

/** What the composer and the thread ask of the stream: send, retry, answer an approval. */
export function useChatActions({ chat, run, send: sendOptions, conversationPath, onError }: Options) {
  const requestOptions = { body: sendOptions };

  /** The run this tab starts is its own to report on; core's earlier `lastRun` no longer describes the thread. */
  function begin() {
    run.setLastRun(null);
    run.setStreamError(undefined);
  }

  function send(text: string) {
    begin();
    // The URL follows the conversation without remounting the stream (Next syncs native history calls).
    if (chat.messages.length === 0) window.history.replaceState(null, "", conversationPath);
    void chat.sendMessage({ text }, requestOptions);
  }

  function retry() {
    begin();
    void chat.regenerate({ messageId: regenerateTarget(chat.messages), ...requestOptions });
  }

  function decide({ approvalId, approved, always }: ApprovalDecision) {
    const reason = always ? ALWAYS_ALLOW_REASON : undefined;
    Promise.resolve(
      chat.addToolApprovalResponse({ id: approvalId, approved, reason, options: requestOptions }),
    ).catch(onError);
  }

  return { send, retry, decide };
}
