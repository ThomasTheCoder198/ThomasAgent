import { describe, expect, it } from "vitest";

import type { ChatMessage } from "./contract";
import { createChatTransport, regenerateTarget, toChatBody } from "./transport";

const message: ChatMessage = { id: "m1", role: "user", parts: [{ type: "text", text: "Xin chào" }] };

describe("toChatBody", () => {
  it("sends only the newest message with the chosen agent and model", () => {
    expect(
      toChatBody({
        id: "c1",
        trigger: "submit-message",
        messageId: undefined,
        messages: [message],
        options: { modelId: "m-2", agentId: "a-1" },
      }),
    ).toEqual({
      id: "c1",
      trigger: "submit-message",
      messageId: undefined,
      message,
      modelId: "m-2",
      agentId: "a-1",
    });
  });

  it("sends the assistant message that carries the decisions, as the continuation core expects (R3)", () => {
    const decided: ChatMessage = {
      id: "asst_1",
      role: "assistant",
      parts: [
        {
          type: "dynamic-tool",
          toolName: "app_sample_create_note",
          toolCallId: "call_1",
          state: "approval-responded",
          input: { title: "Họp" },
          approval: { id: "appr_1", approved: true, reason: "always-allow" },
        },
      ],
    };
    const body = toChatBody({
      id: "c1",
      trigger: "submit-message",
      messageId: "asst_1",
      messages: [message, decided],
      options: { modelId: "m-2", agentId: "a-1" },
    });
    expect(body.message).toBe(decided);
    expect(body.messageId).toBe("asst_1");
    expect(body.trigger).toBe("submit-message");
  });

  it("file parts go up as attachment: URLs, never data:", () => {
    const withFile: ChatMessage = {
      id: "m2",
      role: "user",
      parts: [
        { type: "file", mediaType: "application/pdf", filename: "a.pdf", url: "attachment:3f1c" },
        { type: "text", text: "Tóm tắt" },
      ],
    };
    const body = toChatBody({
      id: "c1",
      trigger: "submit-message",
      messageId: undefined,
      messages: [withFile],
      options: {},
    });
    expect(body.message.parts[0]).toEqual({
      type: "file",
      mediaType: "application/pdf",
      filename: "a.pdf",
      url: "attachment:3f1c",
    });
    for (const url of ["data:application/pdf;base64,QUJD", "https://example.com/a.pdf", "blob:http://x/1"]) {
      const inline: ChatMessage = {
        id: "m3",
        role: "user",
        parts: [{ type: "file", mediaType: "application/pdf", filename: "a.pdf", url }],
      };
      expect(() =>
        toChatBody({
          id: "c1",
          trigger: "submit-message",
          messageId: undefined,
          messages: [inline],
          options: {},
        }),
      ).toThrow(/attachment:/);
    }
  });

  it("drops options that are not strings", () => {
    const body = toChatBody({
      id: "c1",
      trigger: "regenerate-message",
      messageId: "m1",
      messages: [message],
      options: { modelId: 3, agentId: null },
    });
    expect(body.modelId).toBeUndefined();
    expect(body.agentId).toBeUndefined();
  });
});

describe("regenerateTarget", () => {
  const answer: ChatMessage = { id: "a1", role: "assistant", parts: [{ type: "text", text: "Trả lời" }] };

  it("names the last answer, which core replaces under the same id", () => {
    expect(regenerateTarget([message, answer])).toBe("a1");
  });

  it("names the user's message when the run stopped before saving an answer", () => {
    expect(regenerateTarget([message])).toBe("m1");
  });

  // A run that fails before its first part leaves an empty assistant message in the SDK (its `start` chunk created
  // it) but none in core, which would answer NOT_FOUND to that id.
  it("skips an assistant message that has no parts, because core never stored it", () => {
    const empty: ChatMessage = { id: "a2", role: "assistant", parts: [] };
    expect(regenerateTarget([message, empty])).toBe("m1");
  });

  it("names nothing for an empty thread", () => {
    expect(regenerateTarget([])).toBeUndefined();
  });
});

describe("createChatTransport", () => {
  it("remembers the request id it sends, so a stream failure can quote it", () => {
    const { transport, requestId } = createChatTransport("o1", "vi");
    expect(requestId()).toBeUndefined();
    const headers = (transport as unknown as { headers: () => Record<string, string> }).headers();
    expect(requestId()).toBe(headers["X-Request-Id"]);
    expect(requestId()).toMatch(/^req_/);
  });
});
