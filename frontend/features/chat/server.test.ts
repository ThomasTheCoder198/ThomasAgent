import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({ toString: () => "" }),
  headers: async () => new Headers(),
}));

const seen: string[] = [];
function core(routes: Record<string, { status: number; body: unknown }>) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const parsed = new URL(url);
      const path = parsed.pathname + parsed.search;
      seen.push(path);
      const reply = routes[path] ?? { status: 404, body: { error: { code: "NOT_FOUND", message: "x" } } };
      return new Response(JSON.stringify(reply.body), { status: reply.status });
    }),
  );
}
const ok = (data: unknown) => ({ status: 200, body: { data, meta: { requestId: "r" } } });

afterEach(() => {
  vi.unstubAllGlobals();
  seen.length = 0;
});

describe("chat server loaders", () => {
  it("read recents and a conversation under the org", async () => {
    core({
      "/api/v1/orgs/o1/conversations": ok([
        { id: "c1", title: "T", agentId: "a1", lines: ["kb"], updatedAt: "x" },
      ]),
      "/api/v1/orgs/o1/conversations/c1/messages?limit=20": ok([]),
      "/api/v1/orgs/o1/conversations/c1": ok({
        id: "c1",
        title: "T",
        agentId: "a1",
        scope: {},
        messages: [],
      }),
    });
    const { getConversation, listRecents } = await import("./server");
    expect(await listRecents("o1")).toHaveLength(1);
    expect((await getConversation("o1", "c1"))?.id).toBe("c1");
    expect(seen).toEqual([
      "/api/v1/orgs/o1/conversations",
      "/api/v1/orgs/o1/conversations/c1",
      "/api/v1/orgs/o1/conversations/c1/messages?limit=20",
    ]);
  });

  it("answers null for a conversation the org does not have", async () => {
    core({
      "/api/v1/orgs/o1/conversations/other": {
        status: 404,
        body: { error: { code: "CONVERSATION_NOT_FOUND", message: "x" } },
      },
    });
    const { getConversation } = await import("./server");
    await expect(getConversation("o1", "other")).resolves.toBeNull();
  });

  it("resolves the org's effective chat.default by paging chat models, with provider names", async () => {
    core({
      "/api/v1/models?limit=1&capability=chat": ok([
        { id: "m1", displayName: "One", capabilities: ["chat"], contextWindow: 1 },
      ]),
      "/api/v1/models?limit=200&capability=chat": {
        status: 200,
        body: {
          data: [
            { id: "m1", displayName: "One", capabilities: ["chat"], contextWindow: 1 },
            { id: "m2", displayName: "Two", capabilities: ["chat"], contextWindow: 1 },
          ],
          meta: { requestId: "r", page: { cursor: null, limit: 200 } },
        },
      },
      "/api/v1/providers": ok([{ id: "p1", name: "Acme" }]),
      "/api/v1/orgs/o1/model-roles": ok([
        { role: "chat.default", modelId: null, effectiveModelId: "m2", source: "platform" },
      ]),
    });
    const { getModelChoice } = await import("./server");
    const choice = await getModelChoice("o1");
    expect(choice.defaultModelId).toBe("m2");
    expect(choice.models.map((m) => m.id)).toEqual(["m2"]);
    expect(choice.providerNames).toEqual({ p1: "Acme" });
    expect(choice.hasModels).toBe(true);
  });

  it("also resolves the models Agents pin, so the composer can name an Agent's override (FB-20)", async () => {
    core({
      "/api/v1/models?limit=1&capability=chat": ok([
        { id: "m1", displayName: "One", capabilities: ["chat"], contextWindow: 1 },
      ]),
      "/api/v1/models?limit=200&capability=chat": {
        status: 200,
        body: {
          data: [
            { id: "m1", displayName: "One", capabilities: ["chat"], contextWindow: 1 },
            { id: "m2", displayName: "Two", capabilities: ["chat"], contextWindow: 1 },
            { id: "m3", displayName: "Three", capabilities: ["chat"], contextWindow: 1 },
          ],
          meta: { requestId: "r", page: { cursor: null, limit: 200 } },
        },
      },
      "/api/v1/providers": ok([]),
      "/api/v1/orgs/o1/model-roles": ok([
        { role: "chat.default", modelId: null, effectiveModelId: "m1", source: "platform" },
      ]),
    });
    const { getModelChoice } = await import("./server");
    const choice = await getModelChoice("o1", ["m3"]);
    expect(choice.defaultModelId).toBe("m1");
    expect(choice.models.map((m) => m.id).sort()).toEqual(["m1", "m3"]);
  });

  it("leaves the default unset when chat.default is not assigned, never the first listed model", async () => {
    core({
      "/api/v1/models?limit=1&capability=chat": ok([
        { id: "m1", displayName: "One", capabilities: ["chat"], contextWindow: 1 },
      ]),
      "/api/v1/providers": ok([]),
      "/api/v1/orgs/o1/model-roles": ok([
        { role: "chat.default", modelId: null, effectiveModelId: null, source: "none" },
      ]),
    });
    const { getModelChoice } = await import("./server");
    const choice = await getModelChoice("o1");
    expect(choice.defaultModelId).toBeUndefined();
    expect(choice.models).toEqual([]);
    expect(choice.hasModels).toBe(true);
  });

  it("requests no catalog for a member: no models, providers, roles or budget", async () => {
    core({});
    const { getModelChoice } = await import("./server");
    const choice = await getModelChoice("o1", ["m3"], { isPlatformAdmin: false, permissions: ["chat.use"] });
    expect(choice).toMatchObject({ models: [], hasModels: false, defaultModelId: undefined });
    expect(seen).toEqual([]);
    const platform = /\/api\/v1\/(models|providers|model-roles|budget)|\/model-roles|\/budget/;
    expect(seen.filter((path) => platform.test(path))).toEqual([]);
  });
});
