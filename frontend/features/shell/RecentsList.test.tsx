import { act, render as plainRender, screen, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";

vi.mock("./NavLink", () => ({
  NavLink: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a>,
}));

const nav = vi.hoisted(() => ({ path: "/chat" }));
vi.mock("next/navigation", () => ({ usePathname: () => nav.path }));
const api = vi.hoisted(() => ({ apiFetchPage: vi.fn() }));
vi.mock("@/lib/api/client", () => api);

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

  it("loads the new org's conversations when the operator switches org without a server render", async () => {
    api.apiFetchPage.mockResolvedValue({
      data: [{ id: "b1", title: "Của org B", lines: [] }],
      page: { cursor: null, limit: 20 },
    });
    nav.path = "/chat";
    const props = { recents: [row("a1", "Của org A")], orgId: "org-a", orgIds: ["org-a", "org-b"], labels };
    const { rerender } = render(<RecentsList {...props} activeHref="/chat" />);
    expect(screen.getByRole("link", { name: "Của org A" })).toBeInTheDocument();
    expect(api.apiFetchPage).not.toHaveBeenCalled();

    nav.path = "/orgs/org-b/knowledge-bases";
    rerender(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <RecentsList {...props} activeHref="/chat" />
      </NextIntlClientProvider>,
    );
    expect(await screen.findByRole("link", { name: "Của org B" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Của org A" })).toBeNull();
    expect(api.apiFetchPage.mock.calls[0]?.[0]).toContain("/orgs/org-b/conversations");

    // Back on org A: the server's first page is no longer current, so it is fetched again.
    nav.path = "/orgs/org-a/knowledge-bases";
    rerender(
      <NextIntlClientProvider locale="vi" messages={messages}>
        <RecentsList {...props} activeHref="/chat" />
      </NextIntlClientProvider>,
    );
    await waitFor(() =>
      expect(api.apiFetchPage.mock.calls.at(-1)?.[0]).toContain("/orgs/org-a/conversations"),
    );
    nav.path = "/chat";
  });
});
