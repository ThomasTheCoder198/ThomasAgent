import { afterEach, describe, expect, it, vi } from "vitest";

import { responseError } from "../../../../widget/src/frame/client/api";
import { createPreviewApi as create } from "./previewApi";

const createPreviewApi = (scope: Parameters<typeof create>[0]) => create(scope, responseError);

const MESSAGE = { id: "m1", role: "user", parts: [{ type: "text", text: "hi" }] };

afterEach(() => vi.unstubAllGlobals());

describe("createPreviewApi", () => {
  it("sends chat to the operator's org chat route as the signed-in user, bound to the agent", async () => {
    const fetchMock = vi.fn(async () => new Response("data: [DONE]\n\n", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const api = createPreviewApi({ orgId: "org1", agentId: "agent1", locale: () => "vi" });
    const response = await api.request("/chat", {
      method: "POST",
      body: JSON.stringify({ conversationId: undefined, message: MESSAGE }),
    });
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/api/v1/orgs/org1/chat");
    expect(init.credentials).toBe("same-origin");
    const body = JSON.parse(String(init.body)) as Record<string, unknown>;
    expect(body).toMatchObject({ trigger: "submit-message", message: MESSAGE, agentId: "agent1" });
    expect(body.id).toMatch(/^[0-9a-f-]{36}$/);
    expect(response.headers.get("X-Conversation-Id")).toBe(body.id);
    expect(new Headers(init.headers).get("Authorization")).toBeNull();
  });

  it("keeps one conversation id until a new conversation is started", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("", { status: 200 })),
    );
    const api = createPreviewApi({ orgId: "o", agentId: "a", locale: () => "en" });
    const send = () => api.request("/chat", { method: "POST", body: JSON.stringify({ message: MESSAGE }) });
    const first = (await send()).headers.get("X-Conversation-Id");
    expect((await send()).headers.get("X-Conversation-Id")).toBe(first);
    api.newConversation();
    expect((await send()).headers.get("X-Conversation-Id")).not.toBe(first);
  });

  it("maps the stop route to the org run stop", async () => {
    const fetchMock = vi.fn(async () => new Response("", { status: 202 }));
    vi.stubGlobal("fetch", fetchMock);
    const api = createPreviewApi({ orgId: "o", agentId: "a", locale: () => "en" });
    await api.request("/runs/r1/stop", { method: "POST" });
    expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe("/api/v1/orgs/o/runs/r1/stop");
  });

  it("never lists visitors' conversations: the history lookup is empty", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const api = createPreviewApi({ orgId: "o", agentId: "a", locale: () => "en" });
    expect(await api.page("/conversations")).toEqual({ data: [], cursor: null });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("reloads a cut stream from the operator's own conversation messages", async () => {
    const fetchMock = vi.fn(
      async () =>
        new Response(JSON.stringify({ data: [{ id: "m" }], meta: { page: { cursor: null, limit: 50 } } }), {
          status: 200,
        }),
    );
    vi.stubGlobal("fetch", fetchMock);
    const api = createPreviewApi({ orgId: "o", agentId: "a", locale: () => "en" });
    expect(await api.page("/conversations/c1/messages")).toEqual({ data: [{ id: "m" }], cursor: null });
    expect((fetchMock.mock.calls[0] as unknown as [string])[0]).toBe(
      "/api/v1/orgs/o/conversations/c1/messages",
    );
  });

  it("turns a failed chat response into a catalog error the widget can word", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify({ error: { code: "RATE_LIMITED" } }), { status: 429 })),
    );
    const api = createPreviewApi({ orgId: "o", agentId: "a", locale: () => "en" });
    await expect(api.request("/chat", { method: "POST", body: "{}" })).rejects.toMatchObject({
      code: "RATE_LIMITED",
    });
  });
});
