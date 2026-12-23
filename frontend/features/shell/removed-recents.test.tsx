import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { AsAdmin } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { RecentsList } from "./RecentsList";
import { ShellFrame } from "./ShellFrame";

vi.mock("next/navigation", () => ({
  usePathname: () => "/without-header",
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
}));
vi.mock("@/hooks/useMediaQuery", () => ({ useIsBelowMd: () => true }));
vi.mock("@/features/chat/api", () => ({ deleteConversation: vi.fn(async () => {}) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));

const labels = {
  openMenu: "Open menu",
  closeMenu: "Close menu",
  collapse: "Collapse sidebar",
  expand: "Expand sidebar",
  drawerTitle: "Main navigation",
  recents: "Recent",
  recentsEmpty: "Nothing yet",
  recentsRetention: "30 days",
  untitled: "Untitled",
};
// The server's first page from the page load: the layout does not re-render after a delete.
const recents = [
  { id: "c1", title: "Gone soon", lines: [] },
  { id: "c2", title: "Stays", lines: [] },
];

describe("a conversation deleted from the drawer", () => {
  it("stays gone when the drawer is opened again, which mounts a new list", async () => {
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <AsAdmin>
          <ShellFrame
            initialCollapsed={false}
            labels={labels}
            sidebar={
              <RecentsList recents={recents} orgId="org-a" labels={labels} activeHref="/without-header" />
            }
          >
            <p>Page</p>
          </ShellFrame>
        </AsAdmin>
      </NextIntlClientProvider>,
    );
    const open = () => userEvent.click(screen.getByRole("button", { name: labels.openMenu }));
    await open();
    const drawer = await screen.findByRole("dialog", { name: labels.drawerTitle });
    await userEvent.click(within(drawer).getByRole("button", { name: "Delete conversation: Gone soon" }));
    const confirmation = await screen.findByRole("alertdialog");
    await userEvent.click(within(confirmation).getByRole("button", { name: messages.common.delete }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    await open();

    const reopened = await screen.findByRole("dialog", { name: labels.drawerTitle });
    expect(within(reopened).getByRole("link", { name: "Stays" })).toBeInTheDocument();
    expect(within(reopened).queryByRole("link", { name: "Gone soon" })).toBeNull();
  });
});
