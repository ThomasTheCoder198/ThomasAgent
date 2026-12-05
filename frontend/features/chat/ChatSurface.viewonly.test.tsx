import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { ModelChoice } from "@/features/registry/types";
import en from "@/messages/en.json";

import { ChatSurface, type ChatSurfaceProps } from "./ChatSurface";
import type { ChatMessage } from "./contract";
import { viewOnlyOf } from "./view-only";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => "/chat/c1",
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ error: vi.fn(), success: vi.fn() }) }));

const messages: ChatMessage[] = [
  { id: "u1", role: "user", parts: [{ type: "text", text: "Tạo ghi chú họp" }] },
  {
    id: "a1",
    role: "assistant",
    metadata: { runId: "run_1" },
    parts: [
      { type: "text", text: "Tôi cần bạn duyệt.", state: "done" },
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

function surface(over: Partial<ChatSurfaceProps>) {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <ChatSurface
        orgId="o1"
        chatId="c1"
        initialMessages={messages}
        lastRun={{ id: "run_1", status: "awaiting_approval", errorCode: "", requestId: "" }}
        title="Ghi chú"
        agents={[]}
        scope={
          {
            agent: { id: "ag1", name: "Trợ lý" },
            kb: { id: "kb1", name: "KB", missing: false },
            toolSources: [],
          } as unknown as ChatSurfaceProps["scope"]
        }
        modelChoice={{ defaultModelId: undefined, models: [] } as unknown as ModelChoice}
        conversationPath="/chat/c1"
        {...over}
      />
    </NextIntlClientProvider>,
  );
}

describe("a conversation the viewer did not create", () => {
  it("has no composer, no approval answers, no retry and says whose it is", () => {
    surface({ viewOnly: { kind: "member", name: "Ada" } });
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Attach" })).toBeNull();
    expect(screen.getByRole("region", { name: "Needs your approval" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent("Ada's conversation, view only");
  });

  it("keeps the composer on the viewer's own conversation", () => {
    surface({ viewOnly: undefined });
    expect(screen.getByRole("textbox", { name: "Message" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Allow" })).toBeEnabled();
  });

  it("labels widget and MCP conversations by source, since nobody created them in the app", () => {
    surface({ viewOnly: { kind: "widget" } });
    expect(screen.getByRole("status")).toHaveTextContent("Widget visitor's conversation, view only");
  });
});

describe("viewOnlyOf", () => {
  const detail = (
    createdBy: { userId: string; displayName: string } | null,
    source: "platform" | "widget" | "mcp" = "platform",
  ) => ({
    createdBy,
    source,
  });
  it("is writable for the creator and for a new chat", () => {
    expect(viewOnlyOf(detail({ userId: "u1", displayName: "A" }), "u1")).toBeUndefined();
    expect(viewOnlyOf(null, "u1")).toBeUndefined();
  });
  it("is read-only for anyone else, the admin included, with a neutral name when it is empty", () => {
    expect(viewOnlyOf(detail({ userId: "u2", displayName: " Ada " }), "u1")).toEqual({
      kind: "member",
      name: "Ada",
    });
    expect(viewOnlyOf(detail({ userId: "u2", displayName: "" }), "u1")).toEqual({ kind: "unknown" });
  });
  it("names widget and MCP conversations by source", () => {
    expect(viewOnlyOf(detail(null, "widget"), "u1")).toEqual({ kind: "widget" });
    expect(viewOnlyOf(detail(null, "mcp"), "u1")).toEqual({ kind: "mcp" });
  });
});
