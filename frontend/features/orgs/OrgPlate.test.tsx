import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { stubIntersectionObserver } from "@/hooks/intersection-stub";
import messages from "@/messages/en.json";
import type { FetchPage } from "@/lib/pagination";

import type { Organization } from "./contract";
import { OrgPlate } from "./OrgPlate";

const nav = vi.hoisted(() => ({ pathname: "/chat" }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
  usePathname: () => nav.pathname,
}));
const switching = vi.hoisted(() => ({ switchOrg: vi.fn() }));
vi.mock("./actions", () => switching);
const notified = vi.hoisted(() => ({ problem: vi.fn() }));
vi.mock("@/lib/notify", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/notify")>()),
  notifyProblem: notified.problem,
}));
const listPage = vi.hoisted(() => vi.fn());
vi.mock("./api", () => ({
  listOrganizationsPage: () => listPage,
  createOrganization: vi.fn(),
  retryOrganization: vi.fn(),
  updateOrganization: vi.fn(),
}));

const demo: Organization = {
  id: "o1",
  name: "Công ty Demo",
  deletedAt: null,
  purgeAfter: null,
  purgeStartedAt: null,
  deleteRetentionSeconds: 604800,
  externalParsing: true,
  ragxStatus: "ready",
  ragxErrorCode: null,
  settingsSynced: true,
  defaultKnowledgeBaseId: null,
  createdAt: "2026-10-10T00:00:00Z",
  updatedAt: "2026-10-10T00:00:00Z",
};

function plate() {
  return (
    <NextIntlClientProvider locale="en" messages={messages}>
      <OrgPlate orgs={[demo]} current={demo} />
    </NextIntlClientProvider>
  );
}

describe("OrgPlate", () => {
  beforeEach(() => {
    nav.pathname = "/chat";
    listPage.mockReset();
    switching.switchOrg.mockReset();
    notified.problem.mockReset();
  });

  afterEach(() => vi.unstubAllGlobals());

  it("shows the first page and loads the next one when the end of the menu scrolls into view", async () => {
    const io = stubIntersectionObserver();
    const first = ["Org 1", "Org 2", "Org 3", "Org 4", "Org 5"].map((name, i) => ({
      ...demo,
      id: `p${i}`,
      name,
    }));
    const sixth = { ...demo, id: "p5", name: "Org 6" };
    (listPage as ReturnType<typeof vi.fn<FetchPage<Organization>>>).mockResolvedValue({
      data: [sixth],
      page: { cursor: null, limit: 5 },
    });
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={first} nextCursor="cur5" current={first[0] ?? null} />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("button", { name: /Organization: Org 1/ }));
    expect(await screen.findAllByRole("menuitem")).toHaveLength(5 + 3);
    expect(screen.getByRole("searchbox", { name: "Search organizations" })).toBeInTheDocument();
    act(() => io.show());
    expect(await screen.findByRole("menuitem", { name: /Org 6/ })).toBeInTheDocument();
    expect(listPage).toHaveBeenCalledWith("cur5", 5, "", expect.any(AbortSignal));
  });

  it("sends the search text to the server", async () => {
    stubIntersectionObserver();
    listPage.mockResolvedValue({
      data: [{ ...demo, id: "z", name: "Zeta" }],
      page: { cursor: null, limit: 5 },
    });
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[demo]} nextCursor="more" current={demo} />
      </NextIntlClientProvider>,
    );
    await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
    await userEvent.type(await screen.findByRole("searchbox"), "ze");
    await waitFor(() => expect(listPage).toHaveBeenCalledWith(null, 5, "ze", expect.any(AbortSignal)));
    expect(await screen.findByRole("menuitem", { name: /Zeta/ })).toBeInTheDocument();
  });

  it("keeps rows busy during search, clears with Escape or button, and navigates with arrows", async () => {
    stubIntersectionObserver();
    listPage.mockImplementation(() => new Promise(() => undefined));
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[demo]} nextCursor="more" current={demo} />
      </NextIntlClientProvider>,
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: /Organization:/ }));
    const input = await screen.findByRole("searchbox");
    await user.type(input, "zzz");
    await waitFor(() => expect(listPage).toHaveBeenCalled());
    const row = screen.getByRole("menuitem", { name: new RegExp(demo.name) });
    expect(row.parentElement).toHaveAttribute("aria-busy", "true");
    expect(screen.queryByRole("status")).toBeNull();
    await user.keyboard("{ArrowDown}");
    expect(row).toHaveFocus();
    await user.click(input);
    await user.keyboard("{ArrowUp}");
    expect(row).toHaveFocus();
    await user.click(input);
    await user.keyboard("{Escape}");
    expect(input).toHaveValue("");
    expect(screen.getByRole("menu")).toBeInTheDocument();
    await user.type(input, "a");
    await user.click(screen.getByRole("button", { name: "Clear search" }));
    expect(input).toHaveValue("");
    expect(input).toHaveFocus();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  });

  describe("picking an org", () => {
    const beta = { ...demo, id: "o2", name: "Beta" };
    const open = async () => {
      render(
        <NextIntlClientProvider locale="en" messages={messages}>
          <OrgPlate orgs={[demo, beta]} current={demo} />
        </NextIntlClientProvider>,
      );
      await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
      await userEvent.click(await screen.findByRole("menuitem", { name: /Beta/ }));
    };

    it("opens a new chat in the picked org from a chat page", async () => {
      switching.switchOrg.mockReturnValue(new Promise(() => undefined));
      nav.pathname = "/chat/c1";
      await open();
      expect(switching.switchOrg).toHaveBeenCalledWith("o2", "chat");
      expect(screen.getByRole("menu")).toBeInTheDocument(); // pending: the menu stays open on a spinner
    });

    it("keeps the operator in the Knowledge Base section", async () => {
      switching.switchOrg.mockReturnValue(new Promise(() => undefined));
      nav.pathname = "/orgs/o1/knowledge-bases";
      await open();
      expect(switching.switchOrg).toHaveBeenCalledWith("o2", "knowledge-bases");
    });

    it("reports a refused switch and closes the menu", async () => {
      switching.switchOrg.mockResolvedValue({ ok: false, requestId: "req-1" });
      await open();
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      expect(notified.problem).toHaveBeenCalledWith(
        messages.orgs.switchFailed,
        expect.stringContaining("req-1"),
      );
    });

    it("treats the action's redirect rejection as success: no toast, the menu closes", async () => {
      switching.switchOrg.mockRejectedValue(
        Object.assign(new Error("NEXT_REDIRECT"), { digest: "NEXT_REDIRECT;push;/chat;307;" }),
      );
      await open();
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      expect(notified.problem).not.toHaveBeenCalled();
    });

    it("does nothing but close the menu when the current org is picked", async () => {
      render(plate());
      await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
      await userEvent.click(await screen.findByRole("menuitem", { name: /Công ty Demo/ }));
      expect(switching.switchOrg).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    });
  });

  it("offers no search when everything fits on one page", async () => {
    render(plate());
    await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
    await screen.findAllByRole("menuitem");
    expect(screen.queryByRole("searchbox")).toBeNull();
  });

  it("truncates a 120-character org name and keeps the full name in the title", () => {
    const long = { ...demo, name: "N".repeat(120) };
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[long]} current={long} />
      </NextIntlClientProvider>,
    );
    const name = screen.getByText(long.name);
    expect(name.className).toMatch(/truncate/);
    expect(name).toHaveAttribute("title", long.name);
  });

  it("follows the org in the URL when the server-rendered layout is stale", () => {
    const second = { ...demo, id: "o2", name: "Beta" };
    nav.pathname = "/orgs/o2/knowledge-bases";
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[demo, second]} current={demo} />
      </NextIntlClientProvider>,
    );
    expect(screen.getByRole("button", { name: /Organization: Beta/ })).toBeInTheDocument();
  });

  it("draws the whole first character in the roundel, even outside the BMP", () => {
    const astral = { ...demo, name: "\u{1D56B}elta" };
    const { container, rerender } = render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[astral]} current={astral} />
      </NextIntlClientProvider>,
    );
    expect(container.querySelector("span[aria-hidden]")?.textContent).toBe("\u{1D56B}");
    const empty = { ...demo, name: "" };
    rerender(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgPlate orgs={[empty]} current={empty} />
      </NextIntlClientProvider>,
    );
    expect(container.querySelector("span[aria-hidden]")?.textContent).toBe("");
  });

  // Owner decision P14 (2026-10-14): the ragx admin UI is separate; core's menu never links to it.
  it("has no link out of core in the org menu", async () => {
    render(plate());
    await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
    const items = await screen.findAllByRole("menuitem");
    // An org row also holds its initial and status word, so it is identified by its title (the name).
    expect(items.map((item) => item.getAttribute("title") ?? item.textContent)).toEqual([
      demo.name,
      messages.orgs.settings,
      messages.orgs.new,
      messages.orgs.deletedTitle,
    ]);
    expect(document.querySelector('a[target="_blank"]')).toBeNull();
    expect(messages.orgs).not.toHaveProperty("ragxModels");
  });
});

it("shows a restored organization when refreshed server props arrive while the menu is open", async () => {
  const wrap = (orgs: Organization[]) => (
    <NextIntlClientProvider locale="en" messages={messages}>
      <OrgPlate orgs={orgs} current={demo} />
    </NextIntlClientProvider>
  );
  const view = render(wrap([demo]));
  await userEvent.click(screen.getByRole("button", { name: /Organization: Công ty Demo/ }));
  expect(screen.queryByRole("menuitem", { name: /Restored org/ })).not.toBeInTheDocument();
  view.rerender(wrap([demo, { ...demo, id: "restored", name: "Restored org" }]));
  expect(await screen.findByRole("menuitem", { name: /Restored org/ })).toBeInTheDocument();
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
