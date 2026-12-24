import { ErrorCode } from "../../lib/errors/codes.gen.ts";
import { runTool, startTool, streamText, type RunClock, type Writer } from "./writer.ts";

const TOOL_DURATION_MS = 1800;
const TEXT_WORD_MS = 0;

const mcpCall = (runId: string) => ({
  id: `${runId}-mcp`,
  name: "mcp_notes_get_time",
  input: {},
  meta: { line: "mcp" as const, source: "Notes MCP" },
});

/** Synthetic stream fixtures use the real core line/source and unprefixed Composio tool names. */
export async function runExternalSources(
  writer: Writer,
  clock: RunClock,
  runId: string,
  unavailable: boolean,
) {
  writer.write({ type: "start", messageMetadata: { runId } });
  if (
    !unavailable &&
    !(await runTool(writer, clock, mcpCall(runId), { time: "2026-11-02T12:00:00Z" }, TOOL_DURATION_MS))
  )
    return;
  const call = {
    id: `${runId}-composio`,
    name: "COMPOSIO_SEARCH_TOOLS",
    input: { queries: [{ use_case: "search GitHub" }] },
    meta: { line: "composio" as const, source: "Composio" },
  };
  if (unavailable) {
    startTool(writer, call);
    if (!(await clock.wait(TOOL_DURATION_MS))) return;
    writer.write({
      type: "tool-output-error",
      toolCallId: call.id,
      errorText: ErrorCode.COMPOSIO_UNAVAILABLE,
      dynamic: true,
      toolMetadata: call.meta,
    });
    writer.write({
      type: "data-status",
      data: { key: "composio_unavailable", label: "Không kết nối được Composio" },
    });
  } else if (
    !(await runTool(writer, clock, call, { summary: "Found GitHub search tools." }, TOOL_DURATION_MS))
  )
    return;
  await streamText(
    writer,
    clock,
    `${runId}-answer`,
    unavailable ? "Không thể tìm kiếm qua Composio lúc này." : "Đã lấy giờ và tìm công cụ GitHub.",
    TEXT_WORD_MS,
  );
  writer.write({ type: "finish" });
}
