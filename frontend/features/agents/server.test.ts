import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({ toString: () => "" }),
  headers: async () => new Headers(),
}));

type Reply = { status: number; body: unknown };

const ok = (data: unknown): Reply => ({ status: 200, body: { data, meta: { requestId: "r" } } });
const fail = (status: number, code: string, message: string): Reply => ({
  status,
  body: { error: { code, message } },
});

/** Stubs core: every request is answered from the route table by path. */
function core(routes: Record<string, Reply>) {
  const transport = { ...routes };
  for (const [path, reply] of Object.entries(routes)) {
    const body = reply.body as { data?: { tools?: unknown[]; sourceIds?: string[] }; meta?: unknown };
    if (
      reply.status === 200 &&
      body.data?.tools &&
      (path.endsWith("/composio") || /\/mcp-servers\/[^/]+$/.test(path))
    ) {
      const { tools, ...metadata } = body.data;
      transport[path] = ok(metadata);
      transport[`${path}/tools`] = {
        status: 200,
        body: { data: tools, meta: { page: { cursor: null, limit: 100 } } },
      };
    }
    if (reply.status === 200 && path.endsWith("/tool-sources")) {
      transport[path] = { status: 200, body: { ...body, meta: { page: { cursor: null, limit: 100 } } } };
    }
  }
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const reply = transport[new URL(url).pathname] ?? fail(404, "NOT_FOUND", "missing");
      return new Response(JSON.stringify(reply.body), { status: reply.status });
    }),
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("agents server loaders", () => {
  it("loads Composio's real settings shape and preserves a catalog failure", async () => {
    const settings = {
      configured: true,
      hasKey: true,
      sourceId: "cmp1",
      status: "ok",
      toolkits: ["github"],
      tools: [{ name: "COMPOSIO_SEARCH_TOOLS", policy: "auto" }],
    };
    core({ "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }), "/api/v1/orgs/o1/composio": ok(settings) });
    const { getAgentPage } = await import("./server");
    expect((await getAgentPage("o1", "a1"))?.composio).toEqual({ ok: true, data: settings });
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/composio": fail(503, "INTERNAL_ERROR", "down"),
    });
    expect((await getAgentPage("o1", "a1"))?.composio).toEqual({ ok: false, message: "down" });
  });
  it("previews only eligible MCP tools rather than the discovered summary count", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/mcp-servers": ok([{ id: "mcp1", sourceId: "m1", toolCount: 4 }]),
      "/api/v1/orgs/o1/mcp-servers/mcp1": ok({
        id: "mcp1",
        sourceId: "m1",
        toolCount: 4,
        tools: [
          { policy: "auto", missing: false, needsReview: false },
          { policy: "off", missing: false, needsReview: false },
          { policy: "ask", missing: true, needsReview: false },
          { policy: "auto", missing: false, needsReview: true },
        ],
      }),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1");
    expect(page?.mcpServers).toMatchObject({ ok: true, data: [{ toolCount: 1 }] });
  });
  it("loads apps and source budgets independently for the Agent", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/apps": ok([{ sourceId: "s1" }]),
      "/api/v1/orgs/o1/mcp-servers": ok([{ id: "mcp1", sourceId: "m1" }]),
      "/api/v1/orgs/o1/mcp-servers/mcp1": ok({ sourceId: "m1", tools: [] }),
      "/api/v1/orgs/o1/agents/a1/tool-sources": ok({ sourceIds: ["s1"], toolCount: 6, maxTools: 40 }),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1");
    expect(page?.apps).toEqual({ ok: true, data: [{ sourceId: "s1" }] });
    expect(page?.mcpServers).toEqual({ ok: true, data: [{ sourceId: "m1", tools: [], toolCount: 0 }] });
    expect(page?.toolSources).toEqual({ ok: true, data: { sourceIds: ["s1"], toolCount: 6, maxTools: 40 } });
  });
  it("reads the org's agents and reports a failure instead of an empty list", async () => {
    core({ "/api/v1/orgs/o1/agents": fail(500, "INTERNAL_ERROR", "Lỗi máy chủ") });
    const { listAgents } = await import("./server");
    await expect(listAgents("o1")).resolves.toEqual({ ok: false, message: "Lỗi máy chủ" });
  });
  it("does not present unchecked MCP rows when a tool definition read fails", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/mcp-servers": ok([{ id: "mcp1", sourceId: "m1" }]),
      "/api/v1/orgs/o1/mcp-servers/mcp1": fail(503, "INTERNAL_ERROR", "down"),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1");
    expect(page?.mcpServers).toEqual({ ok: false, message: "down" });
  });

  it("lists the org's KBs through the ragx app proxy and carries failures to their tab", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1", kbId: "kb-1" }),
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases": fail(503, "RAGX_UNAVAILABLE", "Ragx tạm ngưng"),
      "/api/v1/models": fail(500, "INTERNAL_ERROR", "Lỗi máy chủ"),
      "/api/v1/orgs/o1/model-roles": ok([]),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1");
    expect(page?.knowledgeBases).toEqual({ ok: false, message: "Ragx tạm ngưng" });
    expect(page?.models).toEqual({ ok: false, message: "Lỗi máy chủ" });
    expect(page?.roles).toEqual({ ok: true, data: [] });
  });

  it("returns null when core says the agent does not exist", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": fail(404, "AGENT_NOT_FOUND", "x"),
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases": ok([]),
      "/api/v1/models": ok([]),
      "/api/v1/orgs/o1/model-roles": ok([]),
    });
    const { getAgentPage } = await import("./server");
    await expect(getAgentPage("o1", "a1")).resolves.toBeNull();
  });
});
