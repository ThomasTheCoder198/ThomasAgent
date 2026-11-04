import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { DrawerClose } from "./DrawerClose";
import { ShellFrame } from "./ShellFrame";
import { PageHeader } from "./PageHeader";

const nav = vi.hoisted(() => ({ pathname: "/without-header", belowMd: true }));
vi.mock("next/navigation", () => ({ usePathname: () => nav.pathname }));
vi.mock("@/hooks/useMediaQuery", () => ({ useIsBelowMd: () => nav.belowMd }));

const labels = {
  openMenu: "Open menu",
  closeMenu: "Close menu",
  collapse: "Collapse sidebar",
  expand: "Expand sidebar",
  drawerTitle: "Main navigation",
};

function frame(content = <p>Page</p>) {
  return (
    <NextIntlClientProvider locale="en" messages={messages}>
      <ShellFrame
        initialCollapsed={false}
        labels={labels}
        sidebar={
          <aside>
            <header data-testid="sidebar-header">
              <DrawerClose />
            </header>
            <a href="#chat">Recent chat</a>
          </aside>
        }
      >
        {content}
      </ShellFrame>
    </NextIntlClientProvider>
  );
}

beforeEach(() => {
  nav.pathname = "/without-header";
  nav.belowMd = true;
});

describe("ShellFrame drawer", () => {
  it.each(["/tools", "/tools/a1", "/tools/mcp/s1"])("renders one mobile menu on %s", (pathname) => {
    nav.pathname = pathname;
    render(frame(<PageHeader title="Tools" />));
    expect(screen.getAllByRole("button", { name: labels.openMenu })).toHaveLength(1);
  });
  it("opens the sidebar in a named dialog from the top bar and closes it with Escape", async () => {
    render(frame());
    expect(screen.queryByRole("dialog")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: labels.openMenu }));
    const drawer = await screen.findByRole("dialog", { name: labels.drawerTitle });
    expect(drawer).toHaveTextContent("Recent chat");
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.getByRole("button", { name: labels.openMenu })).toHaveFocus();
  });

  it("has exactly one close control and it lives in the sidebar header inside the drawer", async () => {
    render(frame());
    await userEvent.click(screen.getByRole("button", { name: labels.openMenu }));
    const drawer = await screen.findByRole("dialog", { name: labels.drawerTitle });
    const closes = screen.getAllByRole("button", { name: labels.closeMenu });
    expect(closes).toHaveLength(1);
    expect(drawer).toContainElement(closes[0] ?? null);
    expect(within(drawer).getByTestId("sidebar-header")).toContainElement(closes[0] ?? null);
    // Frameless: no Os titlebar or window body wrapping the sidebar.
    expect(drawer.querySelector(".os-window")).toBeNull();
    await userEvent.click(closes[0] as HTMLElement);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("closes when a link inside it is followed", async () => {
    render(frame());
    await userEvent.click(screen.getByRole("button", { name: labels.openMenu }));
    const drawer = await screen.findByRole("dialog");
    await userEvent.click(drawer.querySelector("a") as HTMLElement);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("leaves the menu button to pages with their own header", () => {
    nav.pathname = "/chat/c1";
    render(frame());
    expect(screen.queryByRole("button", { name: labels.openMenu })).toBeNull();
  });
});
