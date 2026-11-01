import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ModelChoice } from "@/features/registry/types";
import type { RunSummary } from "@/lib/core/types";
import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { ChatSurface, type ChatSurfaceProps } from "./ChatSurface";
import type { ChatMessage } from "./contract";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => "/chat/c1",
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ error: vi.fn(), success: vi.fn() }) }));

const modelChoice = { defaultModelId: undefined, models: [] } as unknown as ModelChoice;

const parked: ChatMessage[] = [
  { id: "u1", role: "user", parts: [{ type: "text", text: "Tạo ghi chú họp" }] },
  {
    id: "asst_parked",
    role: "assistant",
    metadata: { runId: "run_1" },
    parts: [
      { type: "text", text: "Tôi cần bạn duyệt trước khi tạo.", state: "done" },
      {
        type: "dynamic-tool",
        toolName: "app_sample_create_note",
        toolCallId: "call_1",
        state: "approval-requested",
        input: { title: "Họp" },
        approval: { id: "appr_1" },
        toolMetadata: { line: "app", source: "Sample App" },
      },
    ],
  },
];

const run = (status: RunSummary["status"]): RunSummary => ({
  id: "run_1",
  status,
  errorCode: "",
  requestId: "req_12345678",
});

function renderSurface(over: Partial<ChatSurfaceProps> = {}, locale: "en" | "vi" = "en") {
  return render(
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : vi_}>
      <ChatSurface
        orgId="o1"
        chatId="c1"
        initialMessages={parked}
        lastRun={run("awaiting_approval")}
        title="Ghi chú"
        agents={[]}
        scope={
          {
            agent: { id: "ag1", name: "Trợ lý" },
            kb: { id: "kb1", name: "KB", missing: false },
            toolSources: [],
          } as unknown as ChatSurfaceProps["scope"]
        }
        modelChoice={modelChoice}
        conversationPath="/chat/c1"
        {...over}
      />
    </NextIntlClientProvider>,
  );
}

describe("ChatSurface with a parked run", () => {
  beforeEach(() => vi.clearAllMocks());

  it("reopening a conversation whose last run awaits approval shows the sign with working buttons, no error notice, and the composer hint", async () => {
    renderSurface();
    const sign = screen.getByRole("region", { name: "Needs your approval" });
    expect(sign).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Allow" })).toBeEnabled();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText("Retry")).toBeNull();
    expect(screen.getByText("Sending a new message cancels the pending approval.")).toBeInTheDocument();
    const field = screen.getByRole("textbox", { name: "Message" });
    expect(field).toBeEnabled();
    await userEvent.type(field, "x");
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled();
  });

  it("offers no retry of the answer while its approval is pending, whether the run parked here or before a reload", () => {
    const { unmount } = renderSurface({ lastRun: null });
    expect(screen.getByRole("region", { name: "Needs your approval" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    unmount();
    renderSurface();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
  });

  it("still offers the retry on a settled answer (control for the test above)", () => {
    const settled: ChatMessage[] = [
      parked[0]!,
      { id: "a2", role: "assistant", parts: [{ type: "text", text: "Xong.", state: "done" }] },
    ];
    renderSurface({ initialMessages: settled, lastRun: run("completed") });
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
  });

  it("says the hint in Vietnamese", () => {
    renderSurface({}, "vi");
    expect(screen.getByText("Gửi tin mới sẽ huỷ yêu cầu duyệt.")).toBeInTheDocument();
  });

  it("keeps a historical interrupted approval labelled after a later answer", () => {
    const messages = structuredClone(parked);
    const part = messages[1]!.parts[1];
    if (part?.type !== "dynamic-tool" || part.state !== "approval-requested") throw new Error("fixture");
    messages[1]!.parts[1] = {
      ...part,
      state: "approval-responded",
      approval: { ...part.approval, approved: true },
    };
    messages.push(
      { id: "u2", role: "user", parts: [{ type: "text", text: "Next" }] },
      { id: "a2", role: "assistant", parts: [{ type: "text", text: "Done" }] },
    );
    renderSurface({ initialMessages: messages, lastRun: run("completed") });
    expect(screen.getByRole("region", { name: "Interrupted" })).toBeInTheDocument();
  });

  it("shows no hint once the approval is closed", () => {
    const closed = structuredClone(parked);
    closed[1]!.parts[1] = {
      type: "dynamic-tool",
      toolName: "app_sample_create_note",
      toolCallId: "call_1",
      state: "output-denied",
      input: { title: "Họp" },
      approval: { id: "appr_1", approved: false, reason: "expired" },
      toolMetadata: { line: "app", source: "Sample App" },
    } as unknown as ChatMessage["parts"][number];
    renderSurface({ initialMessages: closed, lastRun: run("cancelled") });
    expect(screen.queryByText(/cancels the pending approval/)).toBeNull();
    expect(screen.getByText("Expired")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow" })).toBeNull();
  });
});
