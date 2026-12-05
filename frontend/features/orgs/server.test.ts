import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("server-only", () => ({}));

const cookieJar = new Map<string, string>();
let pathname = "/chat";
vi.mock("next/headers", () => ({
  cookies: async () => ({
    toString: () => "",
    get: (name: string) => (cookieJar.has(name) ? { value: cookieJar.get(name) } : undefined),
  }),
  headers: async () => new Headers({ "x-pathname": pathname }),
}));

const org = (id: string) => ({
  id,
  name: id,
  externalParsing: false,
  ragxStatus: "ready",
  ragxErrorCode: null,
  settingsSynced: true,
  defaultKnowledgeBaseId: null,
  createdAt: "2026-10-17T00:00:00Z",
  updatedAt: "2026-10-17T00:00:00Z",
});

/** `orgs` is what core knows; the list answers a first page of `pageSize`, GET /orgs/{id} answers any of them. */
function core(orgs: { id: string }[] | null, pageSize = 100) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input), "http://core.test");
      const id = /\/orgs\/([^/]+)$/.exec(url.pathname)?.[1];
      if (orgs && id) {
        const found = orgs.find((candidate) => candidate.id === id);
        return found
          ? new Response(JSON.stringify({ data: found, meta: { requestId: "r" } }), { status: 200 })
          : new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: "x", requestId: "r" } }), {
              status: 404,
            });
      }
      return orgs
        ? new Response(JSON.stringify({ data: orgs.slice(0, pageSize), meta: { requestId: "r" } }), {
            status: 200,
          })
        : new Response(
            JSON.stringify({ error: { code: "INTERNAL_ERROR", message: "x", requestId: "req_down" } }),
            { status: 500 },
          );
    }),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  cookieJar.clear();
  pathname = "/chat";
});

describe("getCurrentOrg", () => {
  it("prefers the path, then the cookie, then the first org", async () => {
    core([org("a"), org("b"), org("c")]);
    const { getCurrentOrg } = await import("./server");
    cookieJar.set("thomas_org", "b");
    expect((await getCurrentOrg()).org?.id).toBe("b");
    pathname = "/orgs/c/knowledge-bases";
    expect((await getCurrentOrg()).org?.id).toBe("c");
    pathname = "/chat";
    cookieJar.set("thomas_org", "gone");
    expect((await getCurrentOrg()).org?.id).toBe("a");
  });

  it("finds the path org by id even when it is past the first page of the list", async () => {
    core([org("a"), org("b"), org("c")], 1);
    const { getCurrentOrg } = await import("./server");
    pathname = "/orgs/c/knowledge-bases";
    const current = await getCurrentOrg();
    expect(current.org?.id).toBe("c");
    expect(current.orgs.map((o) => o.id)).toEqual(["a"]);
  });

  it("moves a member whose cookie or path names a foreign org to their first org (spec 4.3)", async () => {
    // Core's list is member-filtered and by name; a foreign org answers 404 on GET /orgs/{id}.
    core([org("mine-a"), org("mine-b")]);
    const { getCurrentOrg } = await import("./server");
    cookieJar.set("thomas_org", "foreign");
    expect((await getCurrentOrg()).org?.id).toBe("mine-a");
    pathname = "/orgs/foreign/knowledge-bases";
    expect((await getCurrentOrg()).org?.id).toBe("mine-a");
    cookieJar.delete("thomas_org");
    pathname = "/chat";
    expect((await getCurrentOrg()).org?.id).toBe("mine-a");
  });

  it("reports a failed org list instead of pretending there is no org", async () => {
    core(null);
    const { getCurrentOrg } = await import("./server");
    await expect(getCurrentOrg()).resolves.toEqual({
      org: null,
      orgs: [],
      orgsNext: null,
      failed: true,
      requestId: "req_down",
    });
  });

  it("reports an unreachable core as failed too (Codex round 2 #3)", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new TypeError("fetch failed");
      }),
    );
    const { getCurrentOrg } = await import("./server");
    await expect(getCurrentOrg()).resolves.toMatchObject({ org: null, orgs: [], failed: true });
  });
});
