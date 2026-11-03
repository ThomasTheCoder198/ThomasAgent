import { runTool, startTool, streamText, type RunClock, type Writer } from "./writer.ts";
import { ErrorCode } from "../../lib/errors/codes.gen.ts";

const DEMO_ROWS = 203;
const TOOL_DURATION_MS = 80;
const TEXT_WORD_MS = 0;
const DEMO_IMAGE = "https://example.com/widget.png";
const SOURCE_VARIANTS = 2;
const CONNECT_TTL_MS = 600_000;

const outputs = [
  {
    ui: {
      type: "table",
      columns: [
        { key: "name", label: "Tên" },
        { key: "value", label: "Giá trị" },
      ],
      rows: Array.from({ length: DEMO_ROWS }, (_, index) => ({
        name: `Hàng ${index + 1}`,
        value: index === 0 ? "<script>alert('widget')</script>" : index,
      })),
    },
  },
  {
    ui: {
      type: "cards",
      items: [
        {
          title: "Tài liệu hướng dẫn",
          subtitle: "Kết quả tổng hợp",
          url: "https://example.com/guide",
          image: DEMO_IMAGE,
        },
        {
          title: "Liên kết không an toàn đã bị bỏ",
          url: "javascript:alert(1)",
          image: "data:image/svg+xml,bad",
        },
      ],
    },
  },
  {
    ui: {
      type: "file",
      name: "bao-cao.csv",
      url: "https://example.com/report.csv",
      mimeType: "text/csv",
      sizeBytes: 1024,
    },
  },
  ...["bar", "line"].map((kind) => ({
    ui: {
      type: "chart",
      kind,
      x: ["Tháng 1", "Tháng 2", "Tháng 3"],
      series: [
        { name: "Thu", values: Object.values({ january: 12, february: 8, march: 16 }) },
        { name: "Chi", values: Object.values({ january: -4, february: -6, march: -3 }) },
      ],
    },
  })),
  { summary: "Kiểu mới: kết quả tóm tắt", ui: { type: "future" } },
  { summary: "Dữ liệu lỗi: kết quả tóm tắt", ui: { type: "table", columns: "invalid", rows: [] } },
  { summary: "Connect lỗi: kết quả tóm tắt", ui: { type: "connect" } },
];

function connectOutputs() {
  return [
    {
      ui: {
        type: "connect",
        toolkit: "github",
        url: "https://connect.composio.dev/mock-github",
        expiresAt: new Date(Date.now() + CONNECT_TTL_MS).toISOString(),
      },
    },
    {
      ui: {
        type: "connect",
        toolkit: "expired",
        url: "https://connect.composio.dev/mock-expired",
        expiresAt: new Date(0).toISOString(),
      },
    },
    {
      ui: {
        type: "connect",
        toolkit: "unsafe",
        url: "javascript:alert(1)",
        expiresAt: new Date(Date.now() + CONNECT_TTL_MS).toISOString(),
      },
    },
  ];
}

/** The marker exercises the same streamed and stored tool parts as any source, without calling providers. */
export async function runWidgets(writer: Writer, clock: RunClock, runId: string) {
  writer.write({ type: "start", messageMetadata: { runId } });
  for (const [index, output] of [...outputs, ...connectOutputs()].entries()) {
    if (
      !(await runTool(
        writer,
        clock,
        {
          id: `${runId}-widget-${index}`,
          name: index >= outputs.length ? "COMPOSIO_MANAGE_CONNECTIONS" : `widget_demo_${index}`,
          title: `Kết quả ${index + 1}`,
          input: {},
          meta:
            index >= outputs.length
              ? { line: "composio", source: "Composio" }
              : { line: index % SOURCE_VARIANTS ? "app" : "mcp", source: "Widget demo" },
        },
        output,
        TOOL_DURATION_MS,
      ))
    )
      return;
  }
  await streamText(writer, clock, `${runId}-answer`, "Đã hiển thị kết quả công cụ.", TEXT_WORD_MS);
  writer.write({ type: "finish" });
}

/** Small persisted flow for source-aware failures and returning from a synthetic connect popup. */
export async function runConnectRefresh(writer: Writer, clock: RunClock, runId: string) {
  writer.write({ type: "start", messageMetadata: { runId } });
  for (const source of ["Composio", "Notes MCP"]) {
    const meta = { line: source === "Composio" ? ("composio" as const) : ("mcp" as const), source };
    const call = { id: `${runId}-${source}`, name: "failed_tool", input: {}, meta };
    startTool(writer, call);
    writer.write({
      type: "tool-output-error",
      toolCallId: call.id,
      errorText: ErrorCode.MCP_TOOL_FAILED,
      dynamic: true,
      toolMetadata: meta,
    });
  }
  await runTool(
    writer,
    clock,
    {
      id: `${runId}-connect`,
      name: "COMPOSIO_MANAGE_CONNECTIONS",
      input: {},
      meta: { line: "composio", source: "Composio" },
    },
    connectOutputs()[0],
    TOOL_DURATION_MS,
  );
  await streamText(writer, clock, `${runId}-answer`, "Kết nối tài khoản để tiếp tục.", TEXT_WORD_MS);
  writer.write({ type: "finish" });
}
