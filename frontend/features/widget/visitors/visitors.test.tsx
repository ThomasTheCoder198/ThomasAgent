import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { AssistantMessage } from "@/features/chat/components/AssistantMessage";
import type { ChatMessage } from "@/features/chat/contract";
import type { WidgetConversation, WidgetVisitor } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import en from "@/messages/en.json";
import viMessages from "@/messages/vi.json";

import { VisitorsSection } from "./VisitorsSection";
import { Transcript } from "./Transcript";

const listVisitors = vi.fn();
const listVisitorConversations = vi.fn();
const getVisitorConversation = vi.fn();
const eraseVisitor = vi.fn();
vi.mock("../api", () => ({
  listVisitors: (...a: unknown[]) => listVisitors(...a),
  listVisitorConversations: (...a: unknown[]) => listVisitorConversations(...a),
  getVisitorConversation: (...a: unknown[]) => getVisitorConversation(...a),
  eraseVisitor: (...a: unknown[]) => eraseVisitor(...a),
}));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const named: WidgetVisitor = {
  id: "vis_aaaaaaaaaaaaaaaaaaaaaa",
  name: "Lan Nguyen",
  email: "lan@example.com",
  conversationCount: 2,
  spendUsd: 0.0123,
  createdAt: "2026-11-01T08:00:00Z",
  lastSeenAt: "2026-11-04T09:30:00Z",
};
const anonymous: WidgetVisitor = {
  id: "vis_bbbbbbbbbbbbbbbbbbbbbb",
  name: null,
  email: null,
  conversationCount: 1,
  spendUsd: 0,
  createdAt: "2026-11-02T08:00:00Z",
  lastSeenAt: "2026-11-03T09:30:00Z",
};
const conversation: WidgetConversation = {
  id: "c1",
  title: "Return policy",
  createdAt: "2026-11-04T09:00:00Z",
  updatedAt: "2026-11-04T09:30:00Z",
};
const transcript: WidgetConversation = {
  ...conversation,
  messages: [
    { id: "m1", role: "user", metadata: {}, parts: [{ type: "text", text: "How do I return an item?" }] },
    {
      id: "m2",
      role: "assistant",
      metadata: {},
      parts: [{ type: "text", text: "Within 30 days, with the receipt." }],
    },
  ],
};

function mount() {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <VisitorsSection orgId="o1" agentId="a1" />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  vi.resetAllMocks();
  listVisitors.mockResolvedValue({ items: [named, anonymous], nextCursor: null });
  listVisitorConversations.mockResolvedValue({ items: [conversation] });
  getVisitorConversation.mockResolvedValue(transcript);
});

const v = en.widget.visitors;

describe("VisitorsSection list", () => {
  it("shows a skeleton, then name and email, or the short id when the visitor gave none", async () => {
    mount();
    expect(screen.getByRole("status", { name: v.loading })).toBeInTheDocument();
    expect(await screen.findByText("Lan Nguyen")).toBeInTheDocument();
    expect(screen.getByText("lan@example.com")).toBeInTheDocument();
    expect(screen.getByText("vis_bbbbbb")).toBeInTheDocument();
    expect(screen.queryByText(anonymous.id)).not.toBeInTheDocument();
    expect(listVisitors).toHaveBeenCalledExactlyOnceWith("o1", "a1", "en");
  });

  it("shows conversations and spend for each visitor", async () => {
    mount();
    const row = (await screen.findByText("Lan Nguyen")).closest("tr")!;
    expect(within(row).getByText("2")).toBeInTheDocument();
    expect(within(row).getByText("$0.0123")).toBeInTheDocument();
  });

  it("says so when there are no visitors", async () => {
    listVisitors.mockResolvedValue({ items: [], nextCursor: null });
    mount();
    expect(await screen.findByText(v.empty)).toBeInTheDocument();
  });

  it("loads the next page with the cursor and appends it", async () => {
    listVisitors
      .mockResolvedValueOnce({ items: [named], nextCursor: "cur1" })
      .mockResolvedValueOnce({ items: [anonymous], nextCursor: null });
    mount();
    await userEvent.click(await screen.findByRole("button", { name: v.loadMore }));
    expect(await screen.findByText("vis_bbbbbb")).toBeInTheDocument();
    expect(screen.getByText("Lan Nguyen")).toBeInTheDocument();
    expect(listVisitors).toHaveBeenLastCalledWith("o1", "a1", "en", "cur1");
    expect(screen.queryByRole("button", { name: v.loadMore })).not.toBeInTheDocument();
  });

  it("keeps the next page reachable after erasing the only loaded visitor", async () => {
    listVisitors
      .mockResolvedValueOnce({ items: [named], nextCursor: "cur1" })
      .mockResolvedValueOnce({ items: [anonymous], nextCursor: null });
    eraseVisitor.mockResolvedValue(undefined);
    mount();
    await userEvent.click(await screen.findByRole("button", { name: "Open Lan Nguyen" }));
    await userEvent.click(await screen.findByRole("button", { name: v.erase }));
    const dialog = await screen.findByRole("alertdialog");
    await userEvent.click(within(dialog).getByRole("button", { name: en.common.delete }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
    expect(screen.queryByText(v.empty)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: v.loadMore }));
    expect(await screen.findByText("vis_bbbbbb")).toBeInTheDocument();
    expect(listVisitors).toHaveBeenLastCalledWith("o1", "a1", "en", "cur1");
  });

  it("keeps loaded visitors and retries the same cursor after a later page fails", async () => {
    const error = new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500, undefined, "req-page-2");
    listVisitors
      .mockResolvedValueOnce({ items: [named], nextCursor: "cur1" })
      .mockRejectedValueOnce(error)
      .mockResolvedValueOnce({ items: [anonymous], nextCursor: null });
    mount();
    await userEvent.click(await screen.findByRole("button", { name: v.loadMore }));
    await waitFor(() => expect(notify.error).toHaveBeenCalledWith(error));
    expect(screen.getByText("Lan Nguyen")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: v.loadMore }));
    expect(await screen.findByText("vis_bbbbbb")).toBeInTheDocument();
    expect(listVisitors).toHaveBeenLastCalledWith("o1", "a1", "en", "cur1");
  });

  it("shows the failure with its request id and retries", async () => {
    listVisitors.mockRejectedValueOnce(
      new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500, undefined, "req-9"),
    );
    mount();
    expect(await screen.findByText(v.loadFailed)).toBeInTheDocument();
    expect(screen.getByText("req-9")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: en.common.retry }));
    expect(await screen.findByText("Lan Nguyen")).toBeInTheDocument();
  });
});

describe("VisitorsSection detail and transcript", () => {
  async function openVisitor() {
    mount();
    await userEvent.click(
      await screen.findByRole("button", { name: v.open.replace("{visitor}", "Lan Nguyen") }),
    );
  }

  it("opens a visitor's conversations", async () => {
    await openVisitor();
    expect(await screen.findByRole("button", { name: /Return policy/ })).toBeInTheDocument();
    expect(listVisitorConversations).toHaveBeenCalledExactlyOnceWith("o1", "a1", named.id, "en");
  });

  it("shows an empty conversation list", async () => {
    listVisitorConversations.mockResolvedValue({ items: [] });
    await openVisitor();
    expect(await screen.findByText(v.noConversations)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: v.backToVisitors })).toBeInTheDocument();
  });

  it("retries a conversation list failure and displays its request id", async () => {
    listVisitorConversations.mockRejectedValueOnce(
      new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500, undefined, "req-conversations"),
    );
    await openVisitor();
    expect(await screen.findByText(v.conversationsFailed)).toBeInTheDocument();
    expect(screen.getByText("req-conversations")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: en.common.retry }));
    expect(await screen.findByRole("button", { name: /Return policy/ })).toBeInTheDocument();
  });

  it("retries a transcript failure and then shows its empty state", async () => {
    getVisitorConversation
      .mockRejectedValueOnce(new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500, undefined, "req-transcript"))
      .mockResolvedValueOnce({ ...conversation, messages: [] });
    await openVisitor();
    await userEvent.click(await screen.findByRole("button", { name: /Return policy/ }));
    expect(await screen.findByText(v.transcriptFailed)).toBeInTheDocument();
    expect(screen.getByText("req-transcript")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: en.common.retry }));
    expect(await screen.findByText(v.noMessages)).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  });

  it("opens a read-only transcript without a composer, and goes back", async () => {
    await openVisitor();
    await userEvent.click(await screen.findByRole("button", { name: /Return policy/ }));
    expect(await screen.findByText("How do I return an item?")).toBeInTheDocument();
    expect(screen.getByText("Within 30 days, with the receipt.")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: en.chat.inspect })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: en.chat.regenerate })).not.toBeInTheDocument();
    expect(getVisitorConversation).toHaveBeenCalledExactlyOnceWith("o1", "a1", named.id, "c1", "en");
    await userEvent.click(screen.getByRole("button", { name: v.backToConversations }));
    expect(await screen.findByRole("button", { name: /Return policy/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: v.backToVisitors }));
    expect(await screen.findByText("vis_bbbbbb")).toBeInTheDocument();
  });

  it("erases the visitor only after a confirm that names the consequence, then returns to the list without them", async () => {
    eraseVisitor.mockResolvedValue(undefined);
    await openVisitor();
    await userEvent.click(await screen.findByRole("button", { name: v.erase }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText(v.eraseConfirmBody)).toBeInTheDocument();
    expect(eraseVisitor).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: en.common.delete }));
    await waitFor(() => expect(eraseVisitor).toHaveBeenCalledExactlyOnceWith("o1", "a1", named.id, "en"));
    expect(notify.success).toHaveBeenCalledWith(v.erased);
    expect(await screen.findByText("vis_bbbbbb")).toBeInTheDocument();
    expect(screen.queryByText("Lan Nguyen")).not.toBeInTheDocument();
  });

  it("keeps the visitor and reports the error when core refuses the erase", async () => {
    eraseVisitor.mockRejectedValue(new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500));
    await openVisitor();
    await userEvent.click(await screen.findByRole("button", { name: v.erase }));
    const dialog = await screen.findByRole("alertdialog");
    await userEvent.click(within(dialog).getByRole("button", { name: en.common.delete }));
    await waitFor(() => expect(notify.error).toHaveBeenCalled());
    expect(notify.success).not.toHaveBeenCalled();
    // The dialog stays open for another try and nothing was removed.
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    expect(screen.queryByText("vis_bbbbbb")).not.toBeInTheDocument();
  });
});

describe("stored transcript rendering", () => {
  it.each([
    ["en", en],
    ["vi", viMessages],
  ] as const)("renders stored text and tool output safely in %s", async (locale, messages) => {
    const stored = {
      id: "stored",
      role: "assistant",
      metadata: {},
      parts: [
        { type: "reasoning", text: "Stored reasoning", state: "done" },
        {
          type: "dynamic-tool",
          toolCallId: "call-1",
          toolName: "app_public_lookup",
          state: "output-available",
          input: {},
          output: { result: "<img src=x onerror=alert(1)>", url: "javascript:alert(1)" },
          toolMetadata: { line: "app", source: "Public lookup" },
        },
        {
          type: "text",
          text: "**Stored answer**\n\n<script>alert(1)</script>\n\n[unsafe](javascript:alert%281%29)",
        },
      ],
    } satisfies ChatMessage;
    const { container } = render(
      <NextIntlClientProvider locale={locale} messages={messages}>
        <Transcript conversation={{ ...conversation, messages: [stored] }} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText("Stored answer").tagName).toBe("STRONG");
    await userEvent.click(screen.getByRole("button", { expanded: false }));
    expect(screen.getByText("Stored reasoning")).toBeVisible();
    expect(screen.getByText("<img src=x onerror=alert(1)>")).toBeVisible();
    expect(container.querySelector("script, img, iframe")).toBeNull();
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull();
    expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: messages.chat.inspect })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: messages.chat.regenerate })).not.toBeInTheDocument();
  });

  it("preserves the app chat Inspector callback when supplied", async () => {
    const inspect = vi.fn();
    render(
      <NextIntlClientProvider locale="en" messages={en}>
        <AssistantMessage
          message={transcript.messages![1] as ChatMessage}
          streaming={false}
          onCite={vi.fn()}
          onDecide={vi.fn()}
          onInspect={inspect}
        />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("button", { name: en.chat.inspect }));
    expect(inspect).toHaveBeenCalledTimes(1);
  });
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
