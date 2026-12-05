import { afterEach, describe, expect, it, vi } from "vitest";

import { ADMIN_ACCESS } from "@/lib/permissions/access";

vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({ toString: () => "" }),
  headers: async () => new Headers(),
}));
vi.mock("@/features/budget/server", () => ({
  getBudgetStatus: async () => ({ ok: true, data: {} }),
  getOrgBudgetStatus: async () => ({ ok: true, data: {} }),
}));

const model = (id: string) => ({
  id,
  providerId: "p",
  modelRef: id,
  displayName: id,
  capabilities: ["chat"],
});
const json = (data: unknown, cursor: string | null = null) =>
  new Response(JSON.stringify({ data, meta: { requestId: "r", page: { cursor, limit: 200 } } }), {
    status: 200,
  });

afterEach(() => vi.unstubAllGlobals());

describe("getSettingsData models", () => {
  it("follows the model cursor until the model a role uses is loaded", async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(String(input), "http://core.test");
        urls.push(url.pathname + url.search);
        if (url.pathname === "/api/v1/models") {
          return url.searchParams.get("cursor") ? json([model("m-far")]) : json([model("m1")], "next");
        }
        if (url.pathname === "/api/v1/model-roles") return json([{ role: "chat.default", modelId: "m-far" }]);
        return json([]);
      }),
    );
    const { getSettingsData } = await import("./server");
    const data = await getSettingsData(null, ADMIN_ACCESS);
    expect(data?.models.ok && data.models.data.map((m) => m.id)).toEqual(["m1", "m-far"]);
    expect(urls.filter((u) => u.startsWith("/api/v1/models"))).toHaveLength(2);
  });

  it("stops after the first page when every role's model is already there", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(String(input), "http://core.test");
        if (url.pathname === "/api/v1/models") return json([model("m1")], "more");
        if (url.pathname === "/api/v1/model-roles") return json([{ role: "chat.default", modelId: "m1" }]);
        return json([]);
      }),
    );
    const { getSettingsData } = await import("./server");
    const data = await getSettingsData(null, ADMIN_ACCESS);
    expect(data?.models.ok && data.models.data).toHaveLength(1);
  });
});

describe("getSettingsData for a member", () => {
  it("loads nothing: no provider, model, role, budget or job route is requested", async () => {
    const fetchSpy = vi.fn(async () => json([]));
    vi.stubGlobal("fetch", fetchSpy);
    const { getSettingsData } = await import("./server");
    const member = { isPlatformAdmin: false, permissions: ["members.read"] };
    await expect(getSettingsData("o1", member)).resolves.toBeNull();
    expect(fetchSpy).not.toHaveBeenCalled();
  });
});
