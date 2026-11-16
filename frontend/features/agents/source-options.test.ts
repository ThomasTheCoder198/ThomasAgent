import { afterEach, expect, it, vi } from "vitest";
import { getSourceOptions, previewSourceOptions } from "./source-options";

afterEach(() => vi.unstubAllGlobals());

it("sends the server scope and opaque cursor and preserves response counts", async () => {
  const counts = { all: 123, enabled: 2, attention: 5 };
  const fetch = vi.fn().mockResolvedValue(
    new Response(JSON.stringify({ data: [], meta: { page: { cursor: "next", limit: 10 }, counts } }), {
      status: 200,
    }),
  );
  vi.stubGlobal("fetch", fetch);
  const controller = new AbortController();
  const result = await getSourceOptions(
    "org",
    "agent",
    "cmp",
    "Máy %",
    "on",
    "opaque",
    "en",
    controller.signal,
  );
  const query = new URL(String(fetch.mock.calls[0]![0]), "http://localhost");
  expect(query.pathname).toBe("/api/v1/orgs/org/agents/agent/source-options");
  expect(Object.fromEntries(query.searchParams)).toEqual({
    kind: "composio",
    q: "Máy %",
    scope: "enabled",
    limit: "10",
    cursor: "opaque",
  });
  expect(result).toEqual({ data: [], page: { cursor: "next", limit: 10 }, counts });
});

it("previews the whole draft without changing the stored selection", async () => {
  const fetch = vi
    .fn()
    .mockResolvedValue(
      new Response(JSON.stringify({ data: { toolCount: 42, maxTools: 40 } }), { status: 200 }),
    );
  vi.stubGlobal("fetch", fetch);
  await expect(
    previewSourceOptions("org", "agent", ["unlisted", "new"], "en", new AbortController().signal),
  ).resolves.toEqual({ toolCount: 42, maxTools: 40 });
  expect(fetch.mock.calls[0]![0]).toBe("/api/v1/orgs/org/agents/agent/tool-sources/preview");
  expect(fetch.mock.calls[0]![1]).toMatchObject({
    method: "POST",
    body: JSON.stringify({ sourceIds: ["unlisted", "new"] }),
  });
});
