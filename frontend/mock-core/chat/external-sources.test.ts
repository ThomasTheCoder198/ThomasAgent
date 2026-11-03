import { expect, it, vi } from "vitest";

import { runExternalSources } from "./external-sources";
import { RunClock, type Writer } from "./writer";

function recording() {
  const write = vi.fn<Writer["write"]>();
  const writer: Writer = { write, merge: vi.fn(), onError: undefined };
  return { write, writer };
}

it("streams MCP then the unprefixed Composio tool with core metadata", async () => {
  const { write, writer } = recording();
  await runExternalSources(writer, new RunClock(0), "run", false);
  const inputs = write.mock.calls
    .map(([chunk]) => chunk)
    .filter((chunk) => chunk.type === "tool-input-available");
  expect(inputs).toMatchObject([
    { toolName: "mcp_notes_get_time", toolMetadata: { line: "mcp", source: "Notes MCP" } },
    { toolName: "COMPOSIO_SEARCH_TOOLS", toolMetadata: { line: "composio", source: "Composio" } },
  ]);
});

it("emits one durable unavailable notice with core's Vietnamese label and machine key", async () => {
  const { write, writer } = recording();
  await runExternalSources(writer, new RunClock(0), "run", true);
  const notices = write.mock.calls.map(([chunk]) => chunk).filter((chunk) => chunk.type === "data-status");
  expect(notices).toEqual([
    { type: "data-status", data: { key: "composio_unavailable", label: "Không kết nối được Composio" } },
  ]);
});
