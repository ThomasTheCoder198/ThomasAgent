import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createChatClient, CHAT_RELOAD_DELAY_MS } from "../src/frame/client/chat-client";
import { createSession, readFrameMeta } from "../src/frame/client/session";
import { WidgetApi, WidgetError, errorMessage } from "../src/frame/client/api";
import { readSSE } from "../src/frame/client/sse";
import type { Session } from "../src/frame/client/session";

const sessions: Session[] = [];

const golden = readFileSync(resolve("test/fixtures/widget-run.sse"), "utf8");
const errorGolden = readFileSync(resolve("test/fixtures/widget-error.sse"), "utf8");
const sessionReply = (token = "token-1", credential: string | undefined = "secret") =>
  json({
    visitorId: "visitor-1",
    credential,
    token,
    expiresAt: new Date(Date.now() + 900000).toISOString(),
    requiresIdentity: false,
  });
const json = (data: unknown) => new Response(JSON.stringify({ data }));
const failure = (code: string, status = 401) =>
  new Response(JSON.stringify({ error: { code, details: { retryAfterSeconds: 12 } } }), { status });
function stream(text: string, split = false) {
  const bytes = new TextEncoder().encode(text);
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        if (split) for (const byte of bytes) controller.enqueue(Uint8Array.of(byte));
        else controller.enqueue(bytes);
        controller.close();
      },
    }),
    { headers: { "X-Conversation-Id": "conversation-1" } },
  );
}
function setup(fetcher: typeof fetch, storage?: Storage) {
  const session = createSession({
    key: "wk_test",
    parentOrigin: "https://parent.example",
    fetch: fetcher,
    storage,
  });
  sessions.push(session);
  return { session, client: createChatClient(new WidgetApi("wk_test", session, fetcher)) };
}
afterEach(() => {
  for (const session of sessions.splice(0)) session.dispose();
  vi.useRealTimers();
  localStorage.clear();
});

describe("widget chat transport", () => {
  it.each([false, true])(
    "replays text, source, status, reduced tool and finish (split=%s)",
    async (split) => {
      const fetcher = vi
        .fn<typeof fetch>()
        .mockResolvedValueOnce(sessionReply())
        .mockResolvedValueOnce(stream(golden, split));
      const { client } = setup(fetcher);
      const statuses: string[] = [];
      const unsubscribe = client.onChange((state) => {
        if (state.statusLabel) statuses.push(state.statusLabel);
      });
      await client.send("hello");
      expect(client.state.status).toBe("ready");
      expect(client.state.conversationId).toBe("conversation-1");
      expect(client.state.messages[1]).toMatchObject({
        id: "answer",
        metadata: { runId: "run-1" },
        parts: [
          {
            type: "dynamic-tool",
            toolCallId: "call-1",
            toolName: "Tra cứu",
            state: "output-available",
          },
          { type: "source-document", sourceId: "S1" },
          { type: "text", text: "Xin chào [1]." },
        ],
      });
      expect(statuses).toContain("Đang tìm…");
      expect(client.state.statusLabel).toBeUndefined();
      expect(JSON.parse(String(fetcher.mock.calls[1][1]?.body))).toMatchObject({
        message: { role: "user", parts: [{ type: "text", text: "hello" }] },
      });
      for (const [, options] of fetcher.mock.calls) expect(options?.credentials).toBe("omit");
      expect(new Headers(fetcher.mock.calls[1][1]?.headers).get("Authorization")).toBe(
        "Bearer token-1",
      );
      unsubscribe();
    },
  );

  it("decodes split UTF-8 with the TextDecoder fallback and SSE CRLF/multiline data", async () => {
    vi.stubGlobal("TextDecoderStream", undefined);
    const chunks: unknown[] = [];
    try {
      await readSSE(
        stream(': ping\r\ndata: {"type":\r\ndata: "finish"}\r\n\r\n', true).body!,
        (chunk) => {
          chunks.push(chunk);
        },
      );
      const fetcher = vi
        .fn<typeof fetch>()
        .mockResolvedValueOnce(sessionReply())
        .mockResolvedValueOnce(stream(golden, true));
      const { client } = setup(fetcher);
      await client.send("hello");
      expect(client.state.messages[1].parts[2].text).toBe("Xin chào [1].");
    } finally {
      vi.unstubAllGlobals();
    }
    expect(chunks).toEqual([{ type: "finish" }]);
  });

  it("replays the synthetic core error golden", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(stream(errorGolden));
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.messages[1].parts[0].text).toBe("Đang trả lời");
    expect(client.state.error?.code).toBe("PROVIDER_UNAVAILABLE");
    expect(client.state.status).toBe("error");
  });

  it("successfully retries a request with the refreshed bearer and a fresh request ID", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(failure("VISITOR_TOKEN_INVALID"))
      .mockResolvedValueOnce(sessionReply("token-2", undefined))
      .mockResolvedValueOnce(stream(golden));
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.status).toBe("ready");
    const before = new Headers(fetcher.mock.calls[1][1]?.headers);
    const after = new Headers(fetcher.mock.calls[3][1]?.headers);
    expect(after.get("Authorization")).toBe("Bearer token-2");
    expect(after.get("X-Request-Id")).toMatch(/^req_[a-z0-9-]+$/);
    expect(after.get("X-Request-Id")).not.toBe(before.get("X-Request-Id"));
    expect(fetcher.mock.calls[3][1]?.body).toBe(fetcher.mock.calls[1][1]?.body);
  });

  it.each([
    "RATE_LIMITED",
    "VISITOR_IDENTITY_REQUIRED",
    "WIDGET_BUDGET_EXCEEDED",
    "WIDGET_NOT_FOUND",
  ])("handles HTTP %s without retrying chat", async (code) => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(failure(code, 429));
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.error?.message).toBe(errorMessage(code, "vi", 12));
    expect(client.state.requiresIdentity).toBe(code === "VISITOR_IDENTITY_REQUIRED");
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("honors Retry-After and does not expose an unknown server message", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: { code: "RATE_LIMITED", message: "secret" } }), {
          status: 429,
          headers: { "Retry-After": "17" },
        }),
      );
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.error?.message).toBe(errorMessage("RATE_LIMITED", "vi", 17));
  });

  it("maps stream error codes without displaying arbitrary server content", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(
        stream('data: {"type":"error","errorText":"WIDGET_BUDGET_EXCEEDED"}\n\n'),
      );
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.error?.message).toBe(errorMessage("WIDGET_BUDGET_EXCEEDED"));
    expect(client.state.status).toBe("error");
  });

  it("refreshes on 401 once, retains credentials and never loops", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(failure("VISITOR_TOKEN_INVALID"))
      .mockResolvedValueOnce(sessionReply("token-2", undefined))
      .mockResolvedValueOnce(failure("VISITOR_TOKEN_INVALID"));
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(fetcher).toHaveBeenCalledTimes(4);
    expect(JSON.parse(String(fetcher.mock.calls[2][1]?.body))).toEqual({
      parentOrigin: "https://parent.example",
      pageSessionId: expect.any(String),
      visitorId: "visitor-1",
      credential: "secret",
    });
    expect(client.state.error?.message).toBe("Widget không khả dụng.");
  });

  it("marks a partial frame interrupted then reloads stored messages after the delay", async () => {
    vi.useFakeTimers();
    const partial =
      'data: {"type":"start","messageId":"answer"}\n\ndata: {"type":"text-delta","id":"t1","delta":"partial"}\n\ndata: {"type":';
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(stream(partial))
      .mockResolvedValueOnce(
        json([
          { id: "answer", role: "assistant", parts: [{ type: "text", text: "stored answer" }] },
        ]),
      );
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.messages[1].interrupted).toBe(true);
    expect(fetcher).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(CHAT_RELOAD_DELAY_MS);
    expect(client.state.messages[0].parts[0]).toEqual({ type: "text", text: "stored answer" });
    expect(String(fetcher.mock.calls[2][0])).toContain("/conversations/conversation-1");
  });

  it("finds a newly created conversation through public reads when no ID header is sent", async () => {
    const stored = {
      id: "new-conversation",
      messages: [{ id: "answer", role: "assistant", parts: [{ type: "text", text: "stored" }] }],
    };
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(new Response(golden))
      .mockResolvedValueOnce(json([{ id: "new-conversation" }]))
      .mockResolvedValueOnce(json(stored.messages))
      .mockResolvedValueOnce(stream(golden));
    const { client } = setup(fetcher);
    await client.send("first");
    expect(client.state.conversationId).toBe("new-conversation");
    await client.send("second");
    expect(JSON.parse(String(fetcher.mock.calls[4][1]?.body)).conversationId).toBe(
      "new-conversation",
    );
  });

  it("recovers a new interrupted conversation by matching messages, rather than taking the newest thread", async () => {
    vi.useFakeTimers();
    const stored = {
      id: "matching",
      messages: [
        {
          id: "answer",
          role: "assistant",
          parts: [{ type: "text", text: "complete stored answer" }],
        },
      ],
    };
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(new Response(golden.split('data: {"type":"finish"}')[0]))
      .mockResolvedValueOnce(
        json([{ id: "unrelated", messages: [{ id: "other" }] }, { id: "matching" }]),
      )
      .mockResolvedValueOnce(json(stored.messages))
      .mockResolvedValueOnce(json(stored.messages));
    const { client } = setup(fetcher);
    await client.send("hello");
    expect(client.state.messages[1].interrupted).toBe(true);
    await vi.advanceTimersByTimeAsync(CHAT_RELOAD_DELAY_MS);
    expect(client.state.conversationId).toBe("matching");
    expect(client.state.messages[0].parts[0].text).toBe("complete stored answer");
    expect(fetcher.mock.calls.every(([url]) => !String(url).endsWith("/stream"))).toBe(true);
  });

  it("loads stored conversations and sends stop with the retained run ID", async () => {
    const cancelled = vi.fn();
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(json([]))
      .mockResolvedValueOnce(
        new Response(
          new ReadableStream<Uint8Array>({
            start(c) {
              c.enqueue(
                new TextEncoder().encode(
                  'data: {"type":"start","messageId":"a","messageMetadata":{"runId":"r1"}}\n\n',
                ),
              );
            },
            cancel: cancelled,
          }),
          { headers: { "X-Conversation-Id": "c1" } },
        ),
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }));
    const { client } = setup(fetcher);
    await client.load("c1");
    const sending = client.send("hello");
    await vi.waitFor(() => expect(client.state.messages[1]?.metadata?.runId).toBe("r1"));
    await client.stop();
    await sending;
    expect(cancelled).toHaveBeenCalledOnce();
    expect(String(fetcher.mock.calls[3][0])).toContain("/runs/r1/stop");
    expect(client.state.status).toBe("ready");
  });
});

describe("visitor sessions and catalog errors", () => {
  it("takes parentOrigin from core's frame meta", () => {
    const frameDocument = document.implementation.createHTMLDocument();
    const meta = frameDocument.createElement("meta");
    meta.name = "thomas-widget";
    meta.content = JSON.stringify({ key: "wk_test", parentOrigin: "https://parent.example" });
    frameDocument.head.append(meta);
    expect(readFrameMeta(frameDocument)).toEqual({
      key: "wk_test",
      parentOrigin: "https://parent.example",
    });
  });
  it("persists only the credential, refreshes 60 seconds before expiry", async () => {
    vi.useFakeTimers();
    const fetcher = vi.fn<typeof fetch>().mockImplementation(async () => sessionReply());
    const { session } = setup(fetcher, localStorage);
    await session.get();
    expect(JSON.parse(localStorage.getItem("thomas-widget:wk_test")!)).toEqual({
      visitorId: "visitor-1",
      credential: "secret",
    });
    await vi.advanceTimersByTimeAsync(840000);
    expect(fetcher).toHaveBeenCalledTimes(2);
    await session.get();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });
  it("restores the visitor on a new frame load and coalesces concurrent refreshes", async () => {
    localStorage.setItem(
      "thomas-widget:wk_test",
      JSON.stringify({ visitorId: "visitor-1", credential: "secret" }),
    );
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(sessionReply());
    const { session } = setup(fetcher, localStorage);
    await Promise.all([session.get(), session.get(true), session.get()]);
    expect(fetcher).toHaveBeenCalledOnce();
    expect(JSON.parse(String(fetcher.mock.calls[0][1]?.body)).credential).toBe("secret");
  });
  it("falls back to memory when storage throws and starts a new visitor for a rejected credential", async () => {
    const storage = {
      getItem() {
        throw new Error("blocked");
      },
      setItem() {
        throw new Error("blocked");
      },
    } as unknown as Storage;
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(sessionReply())
      .mockResolvedValueOnce(failure("VISITOR_TOKEN_INVALID"))
      .mockResolvedValueOnce(sessionReply("new"));
    const { session } = setup(fetcher, storage);
    await session.get();
    await session.get(true);
    expect(JSON.parse(String(fetcher.mock.calls[1][1]?.body)).credential).toBe("secret");
    expect(JSON.parse(String(fetcher.mock.calls[2][1]?.body))).toEqual({
      parentOrigin: "https://parent.example",
      pageSessionId: expect.any(String),
    });
  });
  it("provides polite vi/en catalog messages and an identity-form signal", () => {
    expect(errorMessage("RATE_LIMITED", "vi", 12)).toBe("Bạn gửi hơi nhanh, thử lại sau 12 giây");
    expect(errorMessage("WIDGET_BUDGET_EXCEEDED", "en")).toContain("pause");
    expect(errorMessage("WIDGET_NOT_FOUND")).toBe("Widget không khả dụng.");
    expect(new WidgetError("VISITOR_IDENTITY_REQUIRED").requiresIdentity).toBe(true);
    expect(errorMessage("secret provider failure")).not.toContain("secret");
  });
});
