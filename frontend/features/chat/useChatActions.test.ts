import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ChatMessage } from "./contract";
import { useChatActions } from "./useChatActions";
import type { useRunState } from "./useRunRecord";

const onError = vi.fn();

const parked = (id: string, approvalId: string): ChatMessage => ({
  id,
  role: "assistant",
  parts: [
    { type: "text", text: "Tôi sẽ tạo ghi chú.", state: "done" },
    {
      type: "dynamic-tool",
      toolName: "app_sample_create_note",
      toolCallId: `call_${approvalId}`,
      state: "approval-requested",
      input: { title: "Họp" },
      approval: { id: approvalId },
      toolMetadata: { line: "app", source: "Sample App" },
    },
  ],
});

function fakeChat(messages: ChatMessage[] = []) {
  return {
    messages,
    setMessages: vi.fn(),
    sendMessage: vi.fn(async () => undefined),
    regenerate: vi.fn(async () => undefined),
    addToolApprovalResponse: vi.fn(async () => undefined),
  };
}

function fakeRun() {
  return {
    lastRun: null,
    setLastRun: vi.fn(),
    streamError: undefined,
    setStreamError: vi.fn(),
  } as unknown as ReturnType<typeof useRunState>;
}

function actions(chat: ReturnType<typeof fakeChat>, run = fakeRun()) {
  return renderHook(() =>
    useChatActions({
      chat: chat as unknown as Parameters<typeof useChatActions>[0]["chat"],
      run,
      send: { modelId: "m1" },
      conversationPath: "/chat/c1",
      onError,
    }),
  );
}

describe("useChatActions.decide", () => {
  beforeEach(() => vi.clearAllMocks());

  it("always allow sends the always-allow reason with approved true", async () => {
    const chat = fakeChat();
    const { result } = actions(chat);
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true, always: true }));
    expect(chat.addToolApprovalResponse).toHaveBeenCalledWith(
      expect.objectContaining({ id: "appr_1", approved: true, reason: "always-allow" }),
    );
  });

  it("a plain answer carries no reason", async () => {
    const chat = fakeChat();
    const { result } = actions(chat);
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: false }));
    expect(chat.addToolApprovalResponse).toHaveBeenCalledWith(
      expect.objectContaining({ id: "appr_1", approved: false, reason: undefined }),
    );
  });

  it("starts the continuation as this tab's own run, so a stale parked record stops describing the thread", async () => {
    const chat = fakeChat();
    const run = fakeRun();
    const { result } = actions(chat, run);
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    expect(run.setLastRun).toHaveBeenCalledWith(null);
    expect(run.setStreamError).toHaveBeenCalledWith(undefined);
  });

  it("reports a failed answer through onError", async () => {
    const chat = fakeChat();
    const failure = new Error("x");
    chat.addToolApprovalResponse.mockRejectedValueOnce(failure);
    const { result } = actions(chat);
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    expect(onError).toHaveBeenCalledWith(failure);
  });
});

describe("useChatActions.send", () => {
  beforeEach(() => vi.clearAllMocks());

  it("closes every earlier pending approval as superseded before the message goes out, as core does", async () => {
    const chat = fakeChat([parked("asst_parked", "appr_1")]);
    const { result } = actions(chat);
    await act(async () => result.current.send("Thôi, không cần nữa."));
    const [next] = chat.setMessages.mock.calls[0] as unknown as [ChatMessage[]];
    expect(next[0]?.parts[1]).toMatchObject({
      state: "output-denied",
      approval: { id: "appr_1", approved: false, reason: "superseded" },
    });
    expect(chat.setMessages.mock.invocationCallOrder[0]).toBeLessThan(
      chat.sendMessage.mock.invocationCallOrder[0] ?? 0,
    );
  });

  it("sends the tray's files as FileUIPart[] with attachment: URLs beside the text", async () => {
    const chat = fakeChat();
    const { result } = actions(chat);
    const files = [
      { type: "file" as const, mediaType: "application/pdf", filename: "a.pdf", url: "attachment:a1" },
    ];
    await act(async () => result.current.send("Tóm tắt", files));
    expect(chat.sendMessage).toHaveBeenCalledWith({ text: "Tóm tắt", files }, { body: { modelId: "m1" } });
  });

  it("a files-only message carries no empty text part", async () => {
    const chat = fakeChat();
    const { result } = actions(chat);
    const files = [
      { type: "file" as const, mediaType: "image/png", filename: "a.png", url: "attachment:a2" },
    ];
    await act(async () => result.current.send("", files));
    expect(chat.sendMessage).toHaveBeenCalledWith({ files }, { body: { modelId: "m1" } });
  });

  it("leaves the thread alone when nothing is pending", async () => {
    const chat = fakeChat([{ id: "a1", role: "assistant", parts: [{ type: "text", text: "Xong" }] }]);
    const { result } = actions(chat);
    await act(async () => result.current.send("Tiếp"));
    expect(chat.setMessages).not.toHaveBeenCalled();
    expect(chat.sendMessage).toHaveBeenCalled();
  });
});
