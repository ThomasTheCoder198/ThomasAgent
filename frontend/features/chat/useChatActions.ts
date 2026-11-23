"use client";

import type { UseChatHelpers } from "@ai-sdk/react";
import type { FileUIPart } from "ai";

import type { ApprovalDecision } from "./components/ApprovalSign";
import { supersedePendingApprovals } from "./approvals";
import { APPROVAL_REASON, type ChatMessage } from "./contract";
import { regenerateTarget, type ChatSendOptions } from "./transport";
import type { useRunState } from "./useRunRecord";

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

  /** `files` are the tray's ready attachments (`attachment:` URLs only); a files-only message sends no text part. */
  function send(text: string, files: FileUIPart[] = []) {
    begin();
    // The URL follows the conversation without remounting the stream (Next syncs native history calls).
    if (chat.messages.length === 0) window.history.replaceState(null, "", conversationPath);
    // Core closes every pending approval when a new message begins a run (R5); the signs here follow at once.
    const open = supersedePendingApprovals(chat.messages);
    if (open !== chat.messages) chat.setMessages(open);
    const message = files.length === 0 ? { text } : text ? { text, files } : { files };
    void chat.sendMessage(message, requestOptions);
  }

  function retry() {
    begin();
    void chat.regenerate({ messageId: regenerateTarget(chat.messages), ...requestOptions });
  }

  function decide({ approvalId, approved, always }: ApprovalDecision) {
    // The SDK's automatic continuation is this tab's own run: a parked record from before no longer describes the thread.
    begin();
    const reason = always ? APPROVAL_REASON.alwaysAllow : undefined;
    Promise.resolve(
      chat.addToolApprovalResponse({ id: approvalId, approved, reason, options: requestOptions }),
    ).catch(onError);
  }

  return { send, retry, decide };
}
