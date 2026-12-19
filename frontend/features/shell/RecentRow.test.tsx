import { act, fireEvent, render as plainRender, screen, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("./NavLink", () => ({
  NavLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
}));

const nav = vi.hoisted(() => ({ path: "/chat", push: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({
  usePathname: () => nav.path,
  useRouter: () => ({ push: nav.push, refresh: nav.refresh }),
}));
const chat = vi.hoisted(() => ({ deleteConversation: vi.fn() }));
vi.mock("@/features/chat/api", () => chat);
const notify = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), info: vi.fn(), problem: vi.fn() }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/vi.json";

import { RecentsList } from "./RecentsList";
import type { RecentItem } from "./recents";

const labels = {
  recents: "Gần đây",
  recentsEmpty: "Trống",
  recentsRetention: "30 ngày",
  untitled: "Chưa đặt tên",
};
const viewer = "me-1";
const mine: RecentItem = {
  id: "c1",
  title: "Của tôi",
  lines: [],
  source: "platform",
  createdBy: { userId: viewer, displayName: "Tôi" },
};
const theirs: RecentItem = {
  id: "c2",
  title: "Của Lan",
  lines: [],
  source: "platform",
  createdBy: { userId: "u2", displayName: "Lan" },
};
const props = { orgId: "org-a", orgIds: ["org-a"], labels, viewerId: viewer, activeHref: "/chat" };
const render = (ui: ReactElement) =>
  plainRender(
    <NextIntlClientProvider locale="vi" messages={messages}>
      {ui}
    </NextIntlClientProvider>,
  );
const trash = (title: string) => screen.queryByRole("button", { name: `Xoá hội thoại: ${title}` });
const confirm = () => act(async () => void fireEvent.click(screen.getByRole("button", { name: "Xoá" })));

beforeEach(() => {
  vi.clearAllMocks();
  nav.path = "/chat";
});

describe("RecentRow delete", () => {
  it("offers deletion on the viewer's own rows, outside the link", () => {
    render(
      <AsMember codes={presetSet("chat_only")}>
        <RecentsList {...props} recents={[mine]} />
      </AsMember>,
    );
    const button = trash("Của tôi");
    expect(button).toBeInTheDocument();
    expect(button?.closest("a")).toBeNull();
  });

  it("offers deletion on someone else's row only with conversations.delete", () => {
    const { unmount } = render(
      <AsMember codes={presetSet("chat_only")}>
        <RecentsList {...props} recents={[theirs]} />
      </AsMember>,
    );
    expect(trash("Của Lan")).toBeNull();
    unmount();
    render(
      <AsMember codes={[...presetSet("chat_only"), "conversations.delete"]}>
        <RecentsList {...props} recents={[theirs]} />
      </AsMember>,
    );
    expect(trash("Của Lan")).toBeInTheDocument();
  });

  it("lets the platform admin delete anyone's conversation", () => {
    render(
      <AsAdmin>
        <RecentsList {...props} recents={[theirs]} />
      </AsAdmin>,
    );
    expect(trash("Của Lan")).toBeInTheDocument();
  });

  it("opens a dialog naming the conversation; Cancel does not call the API", async () => {
    render(
      <AsAdmin>
        <RecentsList {...props} recents={[mine]} />
      </AsAdmin>,
    );
    fireEvent.click(trash("Của tôi")!);
    expect(await screen.findByText(/Của tôi” và toàn bộ tin nhắn/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Huỷ" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(chat.deleteConversation).not.toHaveBeenCalled();
    expect(screen.getByRole("link", { name: "Của tôi" })).toBeInTheDocument();
  });

  it("deletes through the API, removes the row and toasts; elsewhere it does not navigate", async () => {
    chat.deleteConversation.mockResolvedValue(undefined);
    render(
      <AsAdmin>
        <RecentsList {...props} recents={[mine, theirs]} />
      </AsAdmin>,
    );
    fireEvent.click(trash("Của tôi")!);
    await screen.findByRole("alertdialog");
    await confirm();
    expect(chat.deleteConversation).toHaveBeenCalledWith("org-a", "c1", "vi");
    await waitFor(() => expect(screen.queryByRole("link", { name: "Của tôi" })).toBeNull());
    expect(screen.getByRole("link", { name: /Của Lan/ })).toBeInTheDocument();
    expect(notify.success).toHaveBeenCalledWith(messages.shell.deleteConversationDone);
    expect(nav.push).not.toHaveBeenCalled();
    expect(nav.refresh).not.toHaveBeenCalled();
  });

  it("goes to a new chat when the open conversation is deleted", async () => {
    chat.deleteConversation.mockResolvedValue(undefined);
    nav.path = "/chat/c1";
    render(
      <AsAdmin>
        <RecentsList {...props} recents={[mine]} />
      </AsAdmin>,
    );
    fireEvent.click(trash("Của tôi")!);
    await screen.findByRole("alertdialog");
    await confirm();
    await waitFor(() => expect(nav.push).toHaveBeenCalledWith("/chat"));
    // The refresh mints a new chat id; a push alone keeps the deleted conversation's surface.
    expect(nav.refresh).toHaveBeenCalledTimes(1);
    expect(notify.success).toHaveBeenCalledWith(messages.shell.deleteConversationDone);
    expect(notify.error).not.toHaveBeenCalled();
  });

  it("keeps the row and toasts the error when the delete fails", async () => {
    const error = new ApiError(ErrorCode.FORBIDDEN, "no", 403, undefined, "req-1");
    chat.deleteConversation.mockRejectedValue(error);
    render(
      <AsAdmin>
        <RecentsList {...props} recents={[mine]} />
      </AsAdmin>,
    );
    fireEvent.click(trash("Của tôi")!);
    await screen.findByRole("alertdialog");
    await confirm();
    await waitFor(() => expect(notify.error).toHaveBeenCalledWith(error));
    expect(screen.getByRole("link", { name: "Của tôi", hidden: true })).toBeInTheDocument();
    expect(nav.push).not.toHaveBeenCalled();
    expect(nav.refresh).not.toHaveBeenCalled();
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
  });
});
