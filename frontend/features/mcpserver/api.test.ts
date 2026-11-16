import { afterEach, describe, expect, it, vi } from "vitest";

import { createMcpKey, listMcpKeys, revokeMcpKey, updateMcpKey } from "./api";

function core(data: unknown, cursor: string | null = null) {
  const fetchMock = vi.fn<typeof fetch>(
    async () =>
      new Response(JSON.stringify({ data, meta: { requestId: "r", page: { cursor, limit: 100 } } }), {
        status: 200,
      }),
  );
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const call = (fetchMock: ReturnType<typeof core>) => {
  const [url, init] = fetchMock.mock.calls[0] ?? [];
  return { url: String(url), method: init?.method ?? "GET", body: init?.body };
};

afterEach(() => vi.unstubAllGlobals());

describe("MCP key API", () => {
  it("lists keys with the endpoint and the next cursor", async () => {
    const fetchMock = core(
      { items: [{ id: "k1" }], endpointUrl: "https://mcp.test/a", serverEnabled: true },
      "n1",
    );
    await expect(listMcpKeys("org", "agent", "en", "c0")).resolves.toEqual({
      items: [{ id: "k1" }],
      endpointUrl: "https://mcp.test/a",
      serverEnabled: true,
      nextCursor: "n1",
    });
    expect(call(fetchMock)).toMatchObject({
      url: expect.stringContaining("/orgs/org/agents/agent/mcp-keys?cursor=c0"),
      method: "GET",
    });
  });

  it("creates with POST and the input as the body", async () => {
    const fetchMock = core({ key: { id: "k1" }, secret: "mcp_x", endpointUrl: "https://mcp.test/a" });
    await createMcpKey("org", "agent", { name: "Claude Code", ratePerMinute: 30 }, "en");
    expect(call(fetchMock)).toMatchObject({
      url: expect.stringMatching(/\/orgs\/org\/agents\/agent\/mcp-keys$/),
      method: "POST",
      body: JSON.stringify({ name: "Claude Code", ratePerMinute: 30 }),
    });
  });

  it("updates with PATCH on the key", async () => {
    const fetchMock = core({ id: "k1" });
    await updateMcpKey("org", "agent", "k1", { name: "Renamed" }, "en");
    expect(call(fetchMock)).toMatchObject({
      url: expect.stringMatching(/\/mcp-keys\/k1$/),
      method: "PATCH",
      body: JSON.stringify({ name: "Renamed" }),
    });
  });

  it("revokes with POST …/revoke", async () => {
    const fetchMock = core({ id: "k1", status: "revoked" });
    await revokeMcpKey("org", "agent", "k1", "en");
    expect(call(fetchMock)).toMatchObject({
      url: expect.stringMatching(/\/mcp-keys\/k1\/revoke$/),
      method: "POST",
    });
  });
});
