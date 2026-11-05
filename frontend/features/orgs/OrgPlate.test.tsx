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
    expect(await screen.findAllByRole("menuitem")).toHaveLength(5 + 2);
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
    expect(items.map((item) => item.textContent)).toEqual([
      demo.name,
      messages.orgs.settings,
      messages.orgs.new,
    ]);
    expect(document.querySelector('a[target="_blank"]')).toBeNull();
    expect(messages.orgs).not.toHaveProperty("ragxModels");
  });
});
