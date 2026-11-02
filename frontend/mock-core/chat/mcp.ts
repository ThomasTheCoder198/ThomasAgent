import { runTool, startTool, streamText, type RunClock, type Writer } from "./writer.ts";

const TOOL_DURATION_MS = 1800;
const TEXT_WORD_MS = 0;

/** Scripted MCP parts exercise streaming and persisted stations without external servers or model calls. */
export async function runMcp(writer: Writer, clock: RunClock, runId: string, unavailable: boolean) {
  writer.write({ type: "start", messageMetadata: { runId } });
  const call = {
    id: `${runId}-mcp`,
    name: "mcp_notes_get_time",
    title: "Get time",
    input: {},
    meta: { line: "mcp" as const, source: "Notes MCP" },
  };
  if (unavailable) {
    startTool(writer, call);
    if (!(await clock.wait(TOOL_DURATION_MS))) return;
    writer.write({
      type: "tool-output-error",
      toolCallId: call.id,
      errorText: "MCP_UNAVAILABLE",
      dynamic: true,
      toolMetadata: call.meta,
    });
    writer.write({
      type: "data-status",
      data: {
        label: "Máy chủ Notes MCP tạm không khả dụng. Câu trả lời có thể thiếu kết quả công cụ.",
        key: "mcp_unavailable",
      },
    });
  } else if (!(await runTool(writer, clock, call, { time: "2026-11-02T12:00:00Z" }, TOOL_DURATION_MS)))
    return;
  await streamText(
    writer,
    clock,
    `${runId}-answer`,
    unavailable ? "Không thể lấy giờ từ Notes MCP lúc này." : "Giờ từ Notes MCP: 12:00 UTC.",
    TEXT_WORD_MS,
  );
  writer.write({ type: "finish" });
}
