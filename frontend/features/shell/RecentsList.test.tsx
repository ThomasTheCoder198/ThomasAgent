import { act, render as plainRender, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("./NavLink", () => ({
  NavLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
}));

import messages from "@/messages/vi.json";

import { RecentsList } from "./RecentsList";
import { announceRecent, mergeRecents, withAnnounced, type RecentItem } from "./recents";

const labels = {
  recents: "Gần đây",
  recentsEmpty: "Hội thoại gần đây sẽ hiện ở đây.",
  recentsRetention: "Tự xoá sau 30 ngày",
  untitled: "Chưa đặt tên",
};
const render = (ui: ReactElement) =>
  plainRender(
    <NextIntlClientProvider locale="vi" messages={messages}>
      {ui}
    </NextIntlClientProvider>,
  );
const row = (id: string, title: string): RecentItem => ({ id, title, lines: [] });

describe("RecentsList", () => {
  it("lists a conversation the chat announces without a navigation, and not twice", () => {
    render(<RecentsList recents={[row("c0", "Cũ")]} labels={labels} activeHref="/chat/c1" />);
    expect(screen.queryByRole("link", { name: "Mới" })).toBeNull();
    act(() => announceRecent(row("c1", "Mới")));
    expect(screen.getByRole("link", { name: "Mới" })).toHaveAttribute("href", "/chat/c1");
    act(() => announceRecent(row("c1", "Mới")));
    expect(screen.getAllByRole("link", { name: "Mới" })).toHaveLength(1);
    expect(screen.getAllByRole("link").map((a) => a.textContent)).toEqual(["Mới", "Cũ"]);
  });

  it("replaces the empty note once something is announced", () => {
    render(<RecentsList recents={[]} labels={labels} activeHref="/chat" />);
    expect(screen.getByText(labels.recentsEmpty)).toBeInTheDocument();
    act(() => announceRecent(row("c1", "Mới")));
    expect(screen.queryByText(labels.recentsEmpty)).toBeNull();
  });

  it("prefers the server's row once the server list has the conversation", () => {
    expect(mergeRecents([row("c1", "Từ server")], [row("c1", "Đã báo"), row("c2", "Khác")])).toEqual([
      row("c2", "Khác"),
      row("c1", "Từ server"),
    ]);
    expect(withAnnounced([row("c1", "a"), row("c2", "b")], row("c1", "c"))).toEqual([
      row("c1", "c"),
      row("c2", "b"),
    ]);
  });
});
