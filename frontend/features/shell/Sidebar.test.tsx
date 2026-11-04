import { render as plainRender, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement } from "react";
import { MessageSquarePlus } from "lucide-react";
import { describe, expect, it } from "vitest";

import messages from "@/messages/vi.json";

import { Sidebar } from "./Sidebar";

const render = (ui: ReactElement) =>
  plainRender(
    <NextIntlClientProvider locale="vi" messages={messages}>
      {ui}
    </NextIntlClientProvider>,
  );

const labels = {
  newChat: "Hội thoại mới",
  search: "Tìm kiếm",
  searchSoon: "Tìm kiếm có ở M2",
  recents: "Gần đây",
  recentsEmpty: "Hội thoại gần đây sẽ hiện ở đây.",
  recentsRetention: "Hội thoại tự xoá sau 30 ngày không hoạt động",
  untitled: "Hội thoại chưa đặt tên",
  tenant: "Self-hosted · 1 tenant",
  nav: "Điều hướng chính",
};
const user = { id: "u1", email: "thomas@example.com", displayName: "Thomas" };

describe("Sidebar", () => {
  it("marks the active item", () => {
    render(
      <Sidebar
        items={[
          { href: "/chat", label: "Chat", icon: MessageSquarePlus },
          { href: "/tools", label: "Tools", icon: MessageSquarePlus, lines: ["mcp"] },
        ]}
        recents={[]}
        user={user}
        labels={labels}
        activeHref="/tools"
      />,
    );
    expect(screen.getByRole("link", { name: /Tools/ })).toHaveAttribute("aria-current", "page");
    expect(screen.getByText("Hội thoại gần đây sẽ hiện ở đây.")).toBeInTheDocument();
    expect(screen.getByText(labels.recentsRetention)).toBeInTheDocument();
  });

  it("truncates long recent titles", () => {
    const title = "Phân tích chi tiết điều khoản hoàn tiền quốc tế cho đơn hàng vận chuyển đường biển 2026";
    render(
      <Sidebar
        items={[]}
        recents={[{ id: "c1", title, lines: ["kb"] }]}
        user={user}
        labels={labels}
        activeHref="/chat"
      />,
    );
    const el = screen.getByText(title);
    expect(el.className).toMatch(/truncate/);
    expect(el).toHaveAttribute("title", title);
  });

  it("labels an untitled conversation, so its link has a visible and an accessible name", () => {
    render(
      <Sidebar
        items={[]}
        recents={[
          { id: "c1", title: "", lines: [] },
          { id: "c2", title: "  ", lines: [] },
        ]}
        user={user}
        labels={labels}
        activeHref="/chat"
      />,
    );
    const links = screen.getAllByRole("link", { name: labels.untitled });
    expect(links.map((link) => link.getAttribute("href"))).toEqual(["/chat/c1", "/chat/c2"]);
    expect(screen.getAllByText(labels.untitled)[0]).toBeVisible();
  });

  it("places the org plate between the brand and the New chat link", () => {
    render(
      <Sidebar
        items={[]}
        recents={[]}
        user={user}
        labels={labels}
        activeHref="/chat"
        org={<span>Org plate</span>}
      />,
    );
    const plate = screen.getByText("Org plate");
    const brand = screen.getByText("ThomasAgent");
    const newChat = screen.getByRole("link", { name: labels.newChat });
    expect(brand.compareDocumentPosition(plate) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(plate.compareDocumentPosition(newChat) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("marks the open conversation in recents", () => {
    render(
      <Sidebar
        items={[]}
        recents={[{ id: "c1", title: "Chính sách hoàn tiền 2026", lines: ["kb", "mcp"] }]}
        user={user}
        labels={labels}
        activeHref="/chat/c1"
      />,
    );
    expect(screen.getByRole("link", { name: /Chính sách hoàn tiền 2026/ })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("offers New chat as a link and keeps search disabled until the palette exists", () => {
    render(<Sidebar items={[]} recents={[]} user={user} labels={labels} activeHref="/chat" />);
    expect(screen.getByRole("link", { name: labels.newChat })).toHaveAttribute("href", "/chat");
    expect(screen.getByRole("button", { name: new RegExp(labels.search) })).toBeDisabled();
  });

  it("keeps the brand and owner name as real text for the folded rail", () => {
    render(<Sidebar items={[]} recents={[]} user={user} labels={labels} activeHref="/chat" />);
    expect(screen.getByText("ThomasAgent").className).toMatch(/group-data-\[collapsed=true\]\/shell:sr-only/);
    expect(screen.getByText("Thomas")).toBeInTheDocument();
  });
});
