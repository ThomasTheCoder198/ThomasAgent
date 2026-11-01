import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { announceRecent } from "@/features/shell/recents";

import { fetchRecents } from "./api";
import type { ChatMessage } from "./contract";
import { useConversationTitle } from "./useConversationTitle";

vi.mock("next-intl", () => ({ useLocale: () => "vi" }));
vi.mock("./api", () => ({ fetchRecents: vi.fn() }));
vi.mock("@/features/shell/recents", () => ({ announceRecent: vi.fn() }));

const user: ChatMessage = { id: "u1", role: "user", parts: [{ type: "text", text: "Câu hỏi đầu" }] };
const answer: ChatMessage = {
  id: "a1",
  role: "assistant",
  parts: [{ type: "text", text: "Đáp", state: "done" }],
};
const stored = {
  id: "c1",
  title: "Câu hỏi đầu",
  agentId: "ag1",
  lines: ["kb", "model"],
  updatedAt: "2026-11-02",
};

type Props = Partial<Parameters<typeof useConversationTitle>[0]>;

function render(over: Props = {}) {
  const props = {
    orgId: "o1",
    chatId: "c1",
    initialTitle: "Hội thoại mới",
    isNew: true,
    busy: false,
    ready: true,
    messages: [user, answer],
    ...over,
  };
  return renderHook((p: typeof props) => useConversationTitle(p), { initialProps: props });
}

describe("useConversationTitle (D6)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchRecents).mockResolvedValue([stored] as Awaited<ReturnType<typeof fetchRecents>>);
  });

  it("reads the stored title once the first stream has ended and tells the sidebar", async () => {
    const { result } = render();
    await waitFor(() => expect(result.current).toBe("Câu hỏi đầu"));
    expect(fetchRecents).toHaveBeenCalledTimes(1);
    expect(fetchRecents).toHaveBeenCalledWith("o1", "vi");
    // The wire carries every line; the sidebar draws tool lines only.
    expect(announceRecent).toHaveBeenCalledWith({ id: "c1", title: "Câu hỏi đầu", lines: ["kb"] });
  });

  it("waits while the first run is still streaming", async () => {
    const { result, rerender } = render({ busy: true, ready: false, messages: [user] });
    await act(async () => undefined);
    expect(fetchRecents).not.toHaveBeenCalled();
    expect(result.current).toBe("Hội thoại mới");
    rerender({
      orgId: "o1",
      chatId: "c1",
      initialTitle: "Hội thoại mới",
      isNew: true,
      busy: false,
      ready: true,
      messages: [user, answer],
    });
    await waitFor(() => expect(result.current).toBe("Câu hỏi đầu"));
  });

  it("asks only once, however many runs follow", async () => {
    const { rerender } = render();
    await waitFor(() => expect(fetchRecents).toHaveBeenCalledTimes(1));
    rerender({
      orgId: "o1",
      chatId: "c1",
      initialTitle: "Hội thoại mới",
      isNew: true,
      busy: false,
      ready: true,
      messages: [user, answer, { ...user, id: "u2" }, { ...answer, id: "a2" }],
    });
    await act(async () => undefined);
    expect(fetchRecents).toHaveBeenCalledTimes(1);
  });

  it("leaves a stored conversation alone: its page already had the title", async () => {
    render({ isNew: false, initialTitle: "Đã có tên" });
    await act(async () => undefined);
    expect(fetchRecents).not.toHaveBeenCalled();
  });

  it("does not ask after a stream that ended in error: core may not have stored the conversation", async () => {
    render({ ready: false, messages: [user] });
    await act(async () => undefined);
    expect(fetchRecents).not.toHaveBeenCalled();
  });

  it("keeps the header as it was when the read fails or the title is empty", async () => {
    vi.mocked(fetchRecents).mockRejectedValueOnce(new Error("offline"));
    const { result } = render();
    await waitFor(() => expect(fetchRecents).toHaveBeenCalledTimes(1));
    await act(async () => undefined);
    expect(result.current).toBe("Hội thoại mới");
    expect(announceRecent).not.toHaveBeenCalled();
  });
});
