import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ModelChoice } from "@/features/registry/types";

import type { ChatMessage } from "./contract";
import { useChatSession } from "./useChatSession";

const onError = vi.hoisted(() => vi.fn());
const staleStopNotice = vi.hoisted(() => vi.fn());
vi.mock("@/lib/notify", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/notify")>()),
  notifyProblem: staleStopNotice,
}));

vi.mock("next-intl", () => ({
  useLocale: () => "vi",
  useTranslations: () => (key: string) => key,
}));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ error: onError }) }));

type Stub =
  | { url: string; status: number; body: unknown; sse?: never }
  | { url: string; status: number; sse: string[]; body?: never };

function chunkOf(type: string) {
  if (type === "text") return { type: "text-start", id: "t1" };
  if (type === "text-end") return { type: "text-end", id: "t1" };
  return { type };
}

/** Each URL answers with the first stub that names it; the AI SDK's own POST is a plain `fetch`. */
function stubFetch(stubs: Stub[]) {
  const mock = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    const stub = stubs.find((s) => url.includes(s.url));
    if (!stub) return new Response(null, { status: 599 });
    if (stub.sse) {
      const chunks = stub.sse.map((type) => `data: ${JSON.stringify(chunkOf(type))}\n\n`);
      return new Response([...chunks, "data: [DONE]\n\n"].join(""), {
        status: stub.status,
        headers: { "content-type": "text/event-stream", "x-vercel-ai-ui-message-stream": "v1" },
      });
    }
    return Response.json(stub.body, { status: stub.status });
  });
  vi.stubGlobal("fetch", mock);
  return mock;
}

const modelChoice = { defaultModelId: "m1", models: [] } as unknown as ModelChoice;

function sessionProps(over: Partial<Parameters<typeof useChatSession>[0]> = {}) {
  return {
    orgId: "o1",
    agentId: "ag1",
    chatId: "c1",
    initialMessages: [] as ChatMessage[],
    initialRun: null,
    modelChoice,
    conversationPath: "/chat/c1",
    ...over,
  };
}

function toolPart(state: string, approval: Record<string, unknown>) {
  return {
    type: "dynamic-tool",
    toolName: "app_sample_create_note",
    toolCallId: "call_1",
    state,
    input: { title: "Họp" },
    approval,
    toolMetadata: { line: "app", source: "Sample App" },
  } as unknown as ChatMessage["parts"][number];
}

function parkedAssistant(approvalId: string): ChatMessage {
  return {
    id: "asst_parked",
    role: "assistant",
    metadata: { runId: "run_1" },
    parts: [toolPart("approval-requested", { id: approvalId })],
  };
}

const storedConversationWithClosedApproval = {
  id: "c1",
  title: "Ghi chú",
  agentId: "ag1",
  scope: null,
  lastRun: { id: "run_1", status: "cancelled", errorCode: "", requestId: "req_1" },
  messages: [
    {
      id: "asst_parked",
      role: "assistant",
      metadata: { runId: "run_1" },
      parts: [toolPart("output-denied", { id: "appr_1", approved: false, reason: "expired" })],
    },
  ],
};

/** Core serves a conversation's messages as their own newest-first pages; the detail carries metadata only. */
function messagesStub(conversation: { messages: unknown[] }): Stub {
  return {
    url: "/conversations/c1/messages",
    status: 200,
    body: { data: [...conversation.messages].reverse(), meta: { page: { cursor: null, limit: 20 } } },
  };
}

describe("useChatSession approvals", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it("stops a parked run with 202, closes its station and returns the composer to idle", async () => {
    const fetchMock = stubFetch([
      { url: "/runs/run_1/stop", status: 202, body: { data: { runId: "run_1", status: "cancelled" } } },
    ]);
    const { result } = renderHook(() =>
      useChatSession(
        sessionProps({
          initialMessages: [parkedAssistant("appr_1")],
          initialRun: { id: "run_1", status: "awaiting_approval", errorCode: "", requestId: "req_1" },
        }),
      ),
    );
    await act(async () => result.current.stop());
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/runs/run_1/stop"),
      expect.objectContaining({ method: "POST" }),
    );
    expect(result.current.views.get("asst_parked")?.stations[0]).toMatchObject({ closedReason: "stopped" });
    expect(result.current.approvalPending).toBe(false);
    expect(result.current.busy).toBe(false);
    expect(onError).not.toHaveBeenCalled();
  });

  it("a parked Stop racing another tab (409 RUN_NOT_ACTIVE) reloads without an extra toast", async () => {
    stubFetch([
      {
        url: "/runs/run_1/stop",
        status: 409,
        body: { error: { code: "RUN_NOT_ACTIVE", message: "x", requestId: "req_stop" } },
      },
      messagesStub(storedConversationWithClosedApproval),
      { url: "/conversations/c1", status: 200, body: { data: storedConversationWithClosedApproval } },
    ]);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.stop());
    await waitFor(() =>
      expect(result.current.messages.at(-1)?.parts[0]).toMatchObject({
        state: "output-denied",
        approval: { reason: "expired" },
      }),
    );
    expect(result.current.approvalPending).toBe(false);
    expect(onError).not.toHaveBeenCalled();
  });

  it("a Stop response arriving after a newer turn cannot replace that turn", async () => {
    let finishStop!: (response: Response) => void;
    const stopped = new Promise<Response>((resolve) => {
      finishStop = resolve;
    });
    stubFetch([{ url: "/chat", status: 200, sse: ["start", "text", "text-end", "finish"] }]);
    const normalFetch = globalThis.fetch;
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) =>
      String(input).includes("/stop") ? stopped : normalFetch(input, init),
    );
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    let pending!: Promise<void>;
    act(() => {
      pending = result.current.stop();
    });
    await act(async () => result.current.send("New question"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const newer = result.current.messages;
    await act(async () => {
      finishStop(Response.json({ data: { runId: "run_1", status: "cancelled" } }));
      await pending;
    });
    expect(result.current.messages).toEqual(newer);
    expect(result.current.notice).toBeUndefined();
  });

  it("a parked Stop answered NOT_FOUND reloads the saved station and explains the stale run", async () => {
    const fetchMock = stubFetch([
      {
        url: "/runs/run_1/stop",
        status: 404,
        body: {
          error: { code: "NOT_FOUND", message: "raw code must not be shown", requestId: "req_missing_stop" },
        },
      },
      messagesStub(storedConversationWithClosedApproval),
      { url: "/conversations/c1", status: 200, body: { data: storedConversationWithClosedApproval } },
    ]);
    const { result } = renderHook(() =>
      useChatSession(
        sessionProps({
          initialMessages: [parkedAssistant("appr_1")],
          initialRun: { id: "run_1", status: "awaiting_approval", errorCode: "", requestId: "req_1" },
        }),
      ),
    );
    await act(async () => result.current.stop());
    await waitFor(() =>
      expect(result.current.views.get("asst_parked")?.stations[0]).toMatchObject({ closedReason: "expired" }),
    );
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes("/conversations/c1"))).toBe(true);
    expect(result.current.approvalPending).toBe(false);
    expect(result.current.notice).not.toMatchObject({ kind: "stream" });
    expect(staleStopNotice).toHaveBeenCalledWith(
      "approvalStale",
      expect.objectContaining({
        props: expect.objectContaining({
          children: expect.arrayContaining([
            expect.objectContaining({
              props: expect.objectContaining({ children: "req_missing_stop" }),
            }),
          ]),
        }),
      }),
    );
  });

  it("a closed approval (409 on the automatic continuation) toasts with the requestId and reloads the stored messages", async () => {
    // addToolApprovalResponse makes no HTTP call; the SDK's automatic continuation POST does, so stub fetch.
    stubFetch([
      {
        url: "/api/v1/orgs/o1/chat",
        status: 409,
        body: { error: { code: "TOOL_APPROVAL_CLOSED", message: "x", requestId: "req_12345678" } },
      },
      messagesStub(storedConversationWithClosedApproval),
      {
        url: "/api/v1/orgs/o1/conversations/c1",
        status: 200,
        body: { data: storedConversationWithClosedApproval, meta: { requestId: "r" } },
      },
    ]);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    await waitFor(() =>
      expect(onError).toHaveBeenCalledWith(
        expect.objectContaining({ code: "TOOL_APPROVAL_CLOSED", requestId: "req_12345678" }),
      ),
    );
    await waitFor(() =>
      expect(result.current.messages.at(-1)?.parts[0]).toMatchObject({ state: "output-denied" }),
    );
    // The reload answers the question a notice would ask: nothing is left to retry.
    await waitFor(() => expect(result.current.notice).not.toMatchObject({ kind: "stream" }));
  });

  it("a missing approval (404) reloads the stored messages the same way", async () => {
    stubFetch([
      {
        url: "/api/v1/orgs/o1/chat",
        status: 404,
        body: { error: { code: "TOOL_APPROVAL_NOT_FOUND", message: "x", requestId: "req_2" } },
      },
      messagesStub(storedConversationWithClosedApproval),
      {
        url: "/api/v1/orgs/o1/conversations/c1",
        status: 200,
        body: { data: storedConversationWithClosedApproval, meta: { requestId: "r" } },
      },
    ]);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    await waitFor(() =>
      expect(result.current.messages.at(-1)?.parts[0]).toMatchObject({ state: "output-denied" }),
    );
  });

  it("keeps the failure notice and its retry when the stored conversation could not be read", async () => {
    const fetchMock = stubFetch([
      {
        url: "/api/v1/orgs/o1/chat",
        status: 409,
        body: { error: { code: "TOOL_APPROVAL_CLOSED", message: "x", requestId: "req_12345678" } },
      },
      {
        url: "/api/v1/orgs/o1/conversations/c1",
        status: 500,
        body: { error: { code: "INTERNAL_ERROR", message: "x", requestId: "req_9" } },
      },
    ]);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes("/conversations/c1"))).toBe(true),
    );
    await act(async () => undefined);
    expect(result.current.notice).toMatchObject({ kind: "stream" });
  });

  it("sending a new message closes earlier pending approval signs locally", async () => {
    stubFetch([{ url: "/api/v1/orgs/o1/chat", status: 200, sse: ["start", "text", "text-end", "finish"] }]);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.send("Thôi, không cần nữa."));
    const old = result.current.messages.find((m) => m.id === "asst_parked");
    expect(old?.parts[0]).toMatchObject({
      state: "output-denied",
      approval: { id: "appr_1", approved: false, reason: "superseded" },
    });
    await waitFor(() => expect(result.current.status).toBe("ready"));
  });

  it("a late stale-approval reload cannot replace a newer turn", async () => {
    let finishRead!: (response: Response) => void;
    const read = new Promise<Response>((resolve) => {
      finishRead = resolve;
    });
    let posts = 0;
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      if (String(input).includes("/conversations/c1")) return read;
      posts += 1;
      if (posts === 1)
        return Promise.resolve(
          Response.json(
            {
              error: { code: "TOOL_APPROVAL_CLOSED", message: "x", requestId: "req_12345678" },
            },
            { status: 409 },
          ),
        );
      return Promise.resolve(
        new Response('data: {"type":"start"}\n\ndata: {"type":"finish"}\n\ndata: [DONE]\n\n', {
          headers: { "content-type": "text/event-stream", "x-vercel-ai-ui-message-stream": "v1" },
        }),
      );
    });
    vi.stubGlobal("fetch", fetchMock);
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.decide({ approvalId: "appr_1", approved: true }));
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes("/conversations/c1"))).toBe(true),
    );
    await act(async () => result.current.send("A newer question"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    const newer = result.current.messages;
    await act(async () =>
      finishRead(Response.json({ data: storedConversationWithClosedApproval, meta: { requestId: "r" } })),
    );
    expect(result.current.messages).toEqual(newer);
    expect(result.current.notice).toBeUndefined();
  });

  it("an interrupted approval remains closed after a later turn", () => {
    stubFetch([]);
    const answered = parkedAssistant("appr_1");
    answered.parts = [toolPart("approval-responded", { id: "appr_1", approved: true })];
    const { result } = renderHook(() =>
      useChatSession(
        sessionProps({
          initialMessages: [
            answered,
            { id: "u2", role: "user", parts: [{ type: "text", text: "Next" }] },
            { id: "a2", role: "assistant", parts: [{ type: "text", text: "Done" }] },
          ],
          initialRun: { id: "run_3", status: "completed", errorCode: "", requestId: "req_3" },
        }),
      ),
    );
    expect(result.current.views.get(answered.id)?.stations[0]).toMatchObject({
      state: "error",
      closedReason: "interrupted",
    });
  });

  it("a parked last run shows no error notice and says a decision is pending", () => {
    stubFetch([]);
    const { result } = renderHook(() =>
      useChatSession(
        sessionProps({
          initialMessages: [parkedAssistant("appr_1")],
          initialRun: { id: "run_1", status: "awaiting_approval", errorCode: "", requestId: "req_1" },
        }),
      ),
    );
    expect(result.current.notice).toEqual({ kind: "awaitingApproval" });
    expect(result.current.approvalPending).toBe(true);
  });

  it("an answered approval whose run ended reads as interrupted in the view, with no buttons to press", () => {
    stubFetch([]);
    const answered: ChatMessage = {
      id: "asst_parked",
      role: "assistant",
      parts: [toolPart("approval-responded", { id: "appr_1", approved: true })],
    };
    const { result } = renderHook(() =>
      useChatSession(
        sessionProps({
          initialMessages: [answered],
          initialRun: { id: "run_2", status: "failed", errorCode: "RUN_INTERRUPTED", requestId: "req_1" },
        }),
      ),
    );
    expect(result.current.views.get("asst_parked")?.stations[0]).toMatchObject({
      closedReason: "interrupted",
    });
    expect(result.current.approvalPending).toBe(false);
  });
});

/** The `modelId` of the chat request body the stream sent last (undefined when it sent none). */
function sentModelId(fetchMock: ReturnType<typeof stubFetch>) {
  const calls = fetchMock.mock.calls as unknown as [RequestInfo | URL, RequestInit?][];
  const call = calls.findLast(([url]) => String(url).includes("/api/v1/orgs/o1/chat"));
  return (JSON.parse(String(call?.[1]?.body)) as { modelId?: string }).modelId;
}

describe("useChatSession model precedence (FB-20): explicit pick > Agent override > org/platform role", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });
  const reply = { url: "/api/v1/orgs/o1/chat", status: 200, sse: ["start", "text", "text-end", "finish"] };
  const agentModels = { ag1: "m-agent" };

  it("shows the Agent's override as the composer model and asks core for no model, so the override applies", async () => {
    const fetchMock = stubFetch([reply]);
    const { result } = renderHook(() => useChatSession(sessionProps({ agentModels })));
    expect(result.current.modelId).toBe("m-agent");
    await act(async () => result.current.send("hi"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(sentModelId(fetchMock)).toBeUndefined();
  });

  it("falls back to the org's effective model for display, also without sending it", async () => {
    const fetchMock = stubFetch([reply]);
    const { result } = renderHook(() => useChatSession(sessionProps()));
    expect(result.current.modelId).toBe("m1");
    await act(async () => result.current.send("hi"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(sentModelId(fetchMock)).toBeUndefined();
  });

  it("sends the model the user picked, over the Agent override", async () => {
    const fetchMock = stubFetch([reply]);
    const { result } = renderHook(() => useChatSession(sessionProps({ agentModels })));
    act(() => result.current.setModelId("m-picked"));
    expect(result.current.modelId).toBe("m-picked");
    await act(async () => result.current.send("hi"));
    await waitFor(() => expect(result.current.status).toBe("ready"));
    expect(sentModelId(fetchMock)).toBe("m-picked");
  });

  it("follows the Agent picker until the user picks a model", () => {
    stubFetch([reply]);
    const models = { ag1: "m-a", ag2: "m-b" };
    const { result, rerender } = renderHook(
      (p: { agentId: string }) => useChatSession(sessionProps({ ...p, agentModels: models })),
      { initialProps: { agentId: "ag1" } },
    );
    expect(result.current.modelId).toBe("m-a");
    rerender({ agentId: "ag2" });
    expect(result.current.modelId).toBe("m-b");
    act(() => result.current.setModelId("m-picked"));
    rerender({ agentId: "ag1" });
    expect(result.current.modelId).toBe("m-picked");
  });
});

describe("useChatSession Stop answered 202 for a run that is already resumed (D2)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it("explains it once with the response's request id and shows the stored thread, not Stopped", async () => {
    const stored = {
      ...storedConversationWithClosedApproval,
      lastRun: { id: "run_2", status: "completed", errorCode: "", requestId: "req_2" },
    };
    const fetchMock = stubFetch([
      messagesStub(stored),
      { url: "/conversations/c1", status: 200, body: { data: stored } },
    ]);
    const normalFetch = globalThis.fetch;
    vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) =>
      String(input).includes("/stop")
        ? Response.json(
            { data: { runId: "run_1", status: "resumed" } },
            { status: 202, headers: { "X-Request-Id": "req_from_stop" } },
          )
        : normalFetch(input, init),
    );
    const { result } = renderHook(() =>
      useChatSession(sessionProps({ initialMessages: [parkedAssistant("appr_1")] })),
    );
    await act(async () => result.current.stop());
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("/conversations/c1"), expect.anything()),
    );
    expect(staleStopNotice).toHaveBeenCalledTimes(1);
    expect(staleStopNotice).toHaveBeenCalledWith(
      "approvalStale",
      expect.objectContaining({
        props: expect.objectContaining({
          children: expect.arrayContaining([
            expect.objectContaining({ props: expect.objectContaining({ children: "req_from_stop" }) }),
          ]),
        }),
      }),
    );
    await waitFor(() => expect(result.current.notice).toBeUndefined());
    expect(result.current.views.get("asst_parked")?.stations[0]).toMatchObject({ closedReason: "expired" });
    expect(onError).not.toHaveBeenCalled();
  });
});
