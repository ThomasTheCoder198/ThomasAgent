"use client";

import { AssistantMessage, UserMessage } from "@/features/chat/components/AssistantMessage";
import type { ChatMessage } from "@/features/chat/contract";
import type { WidgetConversation } from "@/lib/core/types";

const noop = () => undefined;

/**
 * The stored conversation as the visitor had it, drawn with the chat's own message components and no composer.
 * Every answer is `historical`, so an approval left open reads as interrupted and offers no buttons.
 */
export function Transcript({ conversation }: { conversation: WidgetConversation }) {
  // The wire carries AI SDK messages in exactly the stored shape.
  const messages = (conversation.messages ?? []) as ChatMessage[];
  return (
    <div className="border-divider border-t pt-6">
      {messages.map((message) =>
        message.role === "user" ? (
          <UserMessage key={message.id} message={message} />
        ) : (
          <AssistantMessage
            key={message.id}
            message={message}
            streaming={false}
            historical
            onCite={noop}
            onDecide={noop}
          />
        ),
      )}
    </div>
  );
}
