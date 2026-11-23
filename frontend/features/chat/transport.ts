import { DefaultChatTransport } from "ai";

import { attachmentIdOf } from "@/features/attachments/upload-rules";
import type { Locale } from "@/i18n/config";
import { mutationHeaders } from "@/lib/api/client";
import { REQUEST_ID_HEADER } from "@/lib/api/request-id";

import { CHAT_PATHS, type ChatMessage, type ChatRequestBody } from "./contract";

/** Per-request options passed to sendMessage / regenerate (`body`). */
export type ChatSendOptions = { modelId?: string; agentId?: string };

type BodyArgs = {
  id: string;
  trigger: ChatRequestBody["trigger"];
  messageId: string | undefined;
  messages: ChatMessage[];
  options: Record<string, unknown> | undefined;
};

/** `Array.at` index of the message before the last one. */
const SECOND_LAST = -2;

const text = (value: unknown) => (typeof value === "string" ? value : undefined);

/** Only the newest message goes up; core rebuilds history itself (spec §7.1) and binds a new chat to `agentId` (R12). */
export function toChatBody({ id, trigger, messageId, messages, options }: BodyArgs): ChatRequestBody {
  const message = messages.at(-1);
  if (!message) throw new Error("chat transport: nothing to send");
  // Files travel as references to stored attachments (R7); bytes inline would blow core's 1 MiB body limit.
  for (const part of message.parts)
    if (part.type === "file" && attachmentIdOf(part.url) === undefined)
      throw new Error("chat transport: file parts must use attachment: URLs");
  return {
    id,
    trigger,
    messageId,
    message,
    modelId: text(options?.modelId),
    agentId: text(options?.agentId),
  };
}

/**
 * What a retry asks core to regenerate: the AI SDK sends no `messageId` unless `regenerate()` is given one, and core
 * needs it (W7). The last message is the answer to replace, or the user's own message when the run stopped before an
 * answer was saved (an assistant message without parts counts as not saved); core accepts exactly those two.
 */
export function regenerateTarget(messages: ChatMessage[]): string | undefined {
  const last = messages.at(-1);
  // A run that failed before its first part leaves an empty assistant message here that core never stored.
  const target = last?.role === "assistant" && last.parts.length === 0 ? messages.at(SECOND_LAST) : last;
  return target?.id;
}

/**
 * Real HTTP transport to core's chat stream, through the same-origin `/api/v1` rewrite. `requestId()` is the id sent
 * with the latest request: core stores it on the run and echoes it, and the SDK drops an `error` part's own
 * `requestId`, so this is how a failure toast names the request for support.
 */
export function createChatTransport(orgId: string, locale: Locale) {
  let latestRequestId: string | undefined;
  const transport = new DefaultChatTransport<ChatMessage>({
    api: CHAT_PATHS.chat(orgId),
    credentials: "same-origin",
    headers: () => {
      const headers = mutationHeaders(locale);
      latestRequestId = headers[REQUEST_ID_HEADER];
      return headers;
    },
    prepareSendMessagesRequest: ({ id, messages, trigger, messageId, body }) => ({
      body: toChatBody({
        id,
        trigger,
        messageId,
        messages,
        options: body as Record<string, unknown> | undefined,
      }),
    }),
  });
  return { transport, requestId: () => latestRequestId };
}
