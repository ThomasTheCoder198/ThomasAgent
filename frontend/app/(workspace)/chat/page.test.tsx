import { describe, expect, it, vi } from "vitest";

vi.mock("@/features/chat/ChatPage", () => ({ ChatPage: () => null }));

import NewChatPage from "./page";
import ConversationPage from "./[id]/page";

describe("chat routes", () => {
  it("marks the id it mints as fresh, so the page does not look it up", () => {
    const element = NewChatPage();
    expect(element.props).toMatchObject({ fresh: true });
    expect(element.props.chatId).toEqual(expect.any(String));
  });

  it("opens a stored conversation by its own id and requires it to exist", async () => {
    const element = await ConversationPage({ params: Promise.resolve({ id: "abc%20d" }) });
    expect(element.props).toEqual({ chatId: "abc d", requireExisting: true });
  });
});
