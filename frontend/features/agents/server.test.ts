import { afterEach, describe, expect, it, vi } from "vitest";

import { ADMIN_ACCESS } from "@/lib/permissions/access";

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
  it("loads the small stored selection without listing or reading tool source definitions", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/agents/a1/tool-sources": ok({ sourceIds: ["s1"], toolCount: 6, maxTools: 40 }),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1", ADMIN_ACCESS);
    expect(page?.toolSources).toEqual({ ok: true, data: { sourceIds: ["s1"], toolCount: 6, maxTools: 40 } });
    const paths = vi.mocked(fetch).mock.calls.map(([url]) => new URL(String(url)).pathname);
    expect(paths).not.toContain("/api/v1/orgs/o1/apps");
    expect(
      paths.some(
        (path) => path.includes("mcp-servers") || path.endsWith("/composio") || path.endsWith("/tools"),
      ),
    ).toBe(false);
  });
  it("reads the org's agents and reports a failure instead of an empty list", async () => {
    core({ "/api/v1/orgs/o1/agents": fail(500, "INTERNAL_ERROR", "Lỗi máy chủ") });
    const { listAgents } = await import("./server");
    await expect(listAgents("o1")).resolves.toEqual({ ok: false, message: "Lỗi máy chủ" });
  });
  it("lists the org's KBs through the ragx app proxy and carries failures to their tab", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1", kbId: "kb-1" }),
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases": fail(503, "RAGX_UNAVAILABLE", "Ragx tạm ngưng"),
      "/api/v1/models": fail(500, "INTERNAL_ERROR", "Lỗi máy chủ"),
      "/api/v1/orgs/o1/model-roles": ok([]),
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1", ADMIN_ACCESS);
    expect(page?.knowledgeBases).toEqual({ ok: false, message: "Ragx tạm ngưng" });
    expect(page?.models).toEqual({ ok: false, message: "Lỗi máy chủ" });
    expect(page?.roles).toEqual({ ok: true, data: [] });
  });

  it("follows the model pages until the role defaults and the Agent's own override are named", async () => {
    const model = (id: string) => ({ id, displayName: id });
    const pages: Record<string, unknown> = {
      "": { data: [model("first")], meta: { page: { cursor: "c1", limit: 200 } } },
      c1: {
        data: [model("role-default"), model("own-override")],
        meta: { page: { cursor: "c2", limit: 200 } },
      },
    };
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1", modelOverrides: { "chat.default": "own-override" } }),
      "/api/v1/orgs/o1/model-roles": ok([{ role: "chat.default", effectiveModelId: "role-default" }]),
    });
    const others = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (url, init) => {
      const target = new URL(String(url));
      if (target.pathname !== "/api/v1/models") return others(url, init);
      return new Response(JSON.stringify(pages[target.searchParams.get("cursor") ?? ""]), { status: 200 });
    });
    const { getAgentPage } = await import("./server");
    const page = await getAgentPage("o1", "a1", ADMIN_ACCESS);
    expect(page?.models.ok && page.models.data.map((m) => m.id)).toEqual([
      "first",
      "role-default",
      "own-override",
    ]);
  });

  it("returns null when core says the agent does not exist", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": fail(404, "AGENT_NOT_FOUND", "x"),
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases": ok([]),
      "/api/v1/models": ok([]),
      "/api/v1/orgs/o1/model-roles": ok([]),
    });
    const { getAgentPage } = await import("./server");
    await expect(getAgentPage("o1", "a1", ADMIN_ACCESS)).resolves.toBeNull();
  });

  it("requests no platform route for a member and reads only what their codes allow", async () => {
    core({ "/api/v1/orgs/o1/agents/a1": ok({ id: "a1", kbId: "kb-1" }) });
    const { getAgentPage } = await import("./server");
    const chatOnly = {
      isPlatformAdmin: false,
      permissions: ["chat.use", "agents.read", "conversations.read"],
    };
    const page = await getAgentPage("o1", "a1", chatOnly);
    expect(page?.agent.id).toBe("a1");
    const paths = vi.mocked(fetch).mock.calls.map(([url]) => new URL(String(url)).pathname);
    // Only the agent itself: no models, roles, KB list, tool sources or widget.
    expect(paths).toEqual(["/api/v1/orgs/o1/agents/a1"]);
  });

  it("lets a content editor read the KB list, tool sources and widget but never models or roles", async () => {
    core({
      "/api/v1/orgs/o1/agents/a1": ok({ id: "a1" }),
      "/api/v1/orgs/o1/apps/ragx/knowledge-bases": ok([]),
      "/api/v1/orgs/o1/agents/a1/tool-sources": ok({ sourceIds: [], toolCount: 0, maxTools: 40 }),
      "/api/v1/orgs/o1/agents/a1/widget": fail(404, "WIDGET_NOT_FOUND", "x"),
    });
    const { getAgentPage } = await import("./server");
    const { normalize } = await import("@/lib/permissions/set");
    const { PRESETS } = await import("@/lib/permissions/catalog.gen");
    const preset = PRESETS.find((p) => p.key === "content_editor")!;
    await getAgentPage("o1", "a1", { isPlatformAdmin: false, permissions: normalize(preset.permissions) });
    const paths = vi.mocked(fetch).mock.calls.map(([url]) => new URL(String(url)).pathname);
    expect(paths.some((p) => p === "/api/v1/models" || p.endsWith("/model-roles"))).toBe(false);
    expect(paths).toContain("/api/v1/orgs/o1/apps/ragx/knowledge-bases");
  });
});
