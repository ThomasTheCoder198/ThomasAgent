// @vitest-environment node
import type { IncomingMessage, ServerResponse } from "node:http";
import { expect, it, vi } from "vitest";
import { agentToolSources } from "./agent-tool-sources";

vi.mock("./agents.ts", () => ({ listAgentsOf: () => [{ id: "agent" }] }));
vi.mock("./tools.ts", () => ({ appSourcesOf: () => [] }));
vi.mock("./composio.ts", () => ({ composioSourcesOf: () => [] }));
vi.mock("./mcp.ts", () => ({
  mcpSourcesOf: () =>
    ["Khách hàng", "Đồng bộ", "Plain", "Khách%_\\ hàng"].map((name, i) => ({
      id: String(i),
      sourceId: String(i),
      kind: "mcp",
      name,
      slug: i === 2 ? "đơn-hàng" : `source${i}`,
      status: "unknown",
      toolCount: 0,
      reviewCount: 0,
    })),
}));

it.each([
  ["khach", ["Khách hàng", "Khách%_\\ hàng"]],
  ["dong bo", ["Đồng bộ"]],
  ["DONG", ["Đồng bộ"]],
  ["ĐỒNG", ["Đồng bộ"]],
  ["don-hang", ["Plain"]],
  ["%_\\", ["Khách%_\\ hàng"]],
])("folds Vietnamese source-option search %s before paging and counts", async (q, names) => {
  const end = vi.fn();
  const writeHead = vi.fn();
  await agentToolSources(
    {
      method: "GET",
      headers: {},
      url: `/agents/agent/source-options?kind=mcp&q=${encodeURIComponent(q as string)}`,
    } as IncomingMessage,
    { writeHead, end } as unknown as ServerResponse,
    "org",
    "agent",
  );
  expect(writeHead.mock.calls[0]![0]).toBe(200);
  const result = JSON.parse(end.mock.calls[0]![0]);
  expect(result.data.map((row: { name: string }) => row.name).sort()).toEqual([...names].sort());
  expect(result.meta.counts).toEqual({ all: names.length, enabled: 0, attention: names.length });
});
