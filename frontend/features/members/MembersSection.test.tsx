import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { MembersSection } from "./MembersSection";
import type { Member } from "./contract";
import { normalize } from "@/lib/permissions/set";

const row = (over: Partial<Member>): Member => ({
  id: over.email ?? "x",
  email: "x@example.test",
  displayName: "",
  permissions: normalize(["chat.use"]),
  status: "active",
  invitedBy: "u0",
  invitedAt: "2026-12-01T00:00:00Z",
  inviteExpiresAt: "2099-01-01T00:00:00Z",
  joinedAt: null,
  emailStatus: "sent",
  emailSentAt: null,
  ...over,
});

let rows: Member[] = [];
const listPage = vi.fn();
const removeMember = vi.fn();
const resendInvite = vi.fn();
vi.mock("./api", () => ({
  listMembersPage:
    () =>
    (...args: unknown[]) =>
      listPage(...args),
  removeMember: (...a: unknown[]) => removeMember(...a),
  resendInvite: (...a: unknown[]) => resendInvite(...a),
  inviteMember: vi.fn(),
  updateMemberPermissions: vi.fn(),
}));
const notify = { success: vi.fn(), error: vi.fn(), problem: vi.fn(), info: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const mount = (node: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {node}
    </NextIntlClientProvider>,
  );

const menuOf = async (email: string) => {
  await userEvent.click(await screen.findByRole("button", { name: `Actions for ${email}` }));
  return screen.getByRole("menu");
};

describe("MembersSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    rows = [
      row({
        email: "joined@example.test",
        displayName: "Jo Joined",
        permissions: normalize(["chat.use", "conversations.read", "agents.read"]),
      }),
      row({ email: "pending@example.test", status: "invited", emailStatus: "not_configured" }),
      row({ email: "lapsed@example.test", status: "expired" }),
    ];
    listPage.mockImplementation(async () => ({ data: rows, page: { cursor: null, limit: 20 } }));
  });

  it("lists status and a permission summary: the preset's name when it matches, else a count", async () => {
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    const joined = (await screen.findByText("joined@example.test")).closest("tr") as HTMLElement;
    expect(within(joined).getAllByText("Chat only").length).toBeGreaterThan(0);
    const lapsed = screen.getByText("lapsed@example.test").closest("tr") as HTMLElement;
    expect(within(lapsed).getAllByText("Expired").length).toBeGreaterThan(0);
    expect(within(lapsed).getAllByText("2 permissions").length).toBeGreaterThan(0);
    expect(screen.getByText("Jo Joined")).toBeInTheDocument();
  });

  it("asks before removing, and removes only after the confirmation", async () => {
    removeMember.mockResolvedValue(undefined);
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    within(await menuOf("joined@example.test"))
      .getByRole("menuitem", { name: "Remove member" })
      .click();
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText("Remove member: joined@example.test")).toBeInTheDocument();
    expect(removeMember).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove member" }));
    await waitFor(() => expect(removeMember).toHaveBeenCalledWith("org1", "joined@example.test", "en"));
    expect(notify.success).toHaveBeenCalledWith("Removed joined@example.test.");
  });

  it("calls a pending member's removal 'Cancel invitation'", async () => {
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    const menu = await menuOf("pending@example.test");
    expect(within(menu).getByRole("menuitem", { name: "Cancel invitation" })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: "Copy login link" })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: "Resend" })).toBeInTheDocument();
  });

  it("offers Resend, not the login link, on an expired invitation, and says the mail state after it", async () => {
    resendInvite.mockResolvedValue(
      row({ email: "lapsed@example.test", status: "invited", emailStatus: "not_configured" }),
    );
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    const menu = await menuOf("lapsed@example.test");
    expect(within(menu).queryByRole("menuitem", { name: "Copy login link" })).toBeNull();
    await userEvent.click(within(menu).getByRole("menuitem", { name: "Resend" }));
    await waitFor(() => expect(resendInvite).toHaveBeenCalledWith("org1", "lapsed@example.test", "en"));
    expect(notify.success).toHaveBeenCalledWith(messages.members.resentNoMail);
  });

  it("copies the login link", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    await userEvent.click(
      within(await menuOf("pending@example.test")).getByRole("menuitem", { name: "Copy login link" }),
    );
    expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/login`);
    expect(notify.success).toHaveBeenCalledWith(messages.members.linkCopied);
  });

  it("gives a delegated member no actions on their own row or on someone stronger", async () => {
    rows = [
      row({
        email: "me@example.test",
        permissions: normalize(["members.read", "members.update", "chat.use"]),
      }),
      row({ email: "peer@example.test", permissions: normalize(["chat.use"]) }),
      row({ email: "boss@example.test", permissions: normalize(["tools.update", "members.update"]) }),
    ];
    mount(
      <AsMember codes={["members.read", "members.update", "chat.use"]}>
        <MembersSection orgId="org1" selfEmail="Me@Example.test" />
      </AsMember>,
    );
    await screen.findByText("peer@example.test");
    expect(screen.getByRole("button", { name: "Actions for peer@example.test" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Actions for me@example.test" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Actions for boss@example.test" })).toBeNull();
    // No members.create: no Invite button.
    expect(screen.queryByRole("button", { name: "Invite member" })).toBeNull();
  });

  it("shows the Invite button only with members.create", async () => {
    mount(
      <AsMember codes={["members.read", "members.create"]}>
        <MembersSection orgId="org1" selfEmail="me@example.test" />
      </AsMember>,
    );
    await screen.findByText("joined@example.test");
    expect(screen.getByRole("button", { name: "Invite member" })).toBeInTheDocument();
  });

  it("says so when the list fails and offers a retry", async () => {
    listPage.mockRejectedValueOnce(new Error("down"));
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    await userEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByText("joined@example.test")).toBeInTheDocument();
  });

  it("keeps the table mounted while a search loads: no skeleton table flashes before the answer (F2 glitch)", async () => {
    let answer!: (page: unknown) => void;
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    await screen.findByText("joined@example.test");
    const table = screen.getByRole("table");
    listPage.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    );
    const seen: string[] = [];
    const watch = new MutationObserver(() => {
      if (document.querySelector('[data-slot="skeleton"]')) seen.push("skeleton");
      if (!document.body.contains(table)) seen.push("table remounted");
    });
    watch.observe(document.body, { childList: true, subtree: true });
    await userEvent.type(screen.getByRole("searchbox", { name: "Search members" }), "đasa");
    await waitFor(() => expect(listPage).toHaveBeenLastCalledWith(null, 20, "đasa", expect.anything()));
    // The old rows stay, marked busy, until the answer arrives.
    expect(screen.getByText("joined@example.test")).toBeInTheDocument();
    expect(table.closest("[aria-busy]")).not.toBeNull();
    watch.disconnect();
    expect(seen).toEqual([]);
    answer({ data: [], page: { cursor: null, limit: 20 } });
    expect(await screen.findByText(messages.members.noMatch)).toBeInTheDocument();
  });

  it("shows no skeleton when the next search also has no match", async () => {
    listPage.mockImplementation(async () => ({ data: [], page: { cursor: null, limit: 20 } }));
    mount(
      <AsAdmin>
        <MembersSection orgId="org1" selfEmail={null} />
      </AsAdmin>,
    );
    await screen.findByText(messages.members.empty);
    const box = screen.getByRole("searchbox", { name: "Search members" });
    const watch = new MutationObserver(() => {
      if (document.querySelector('[data-slot="skeleton"]')) throw new Error("skeleton flashed");
    });
    watch.observe(document.body, { childList: true, subtree: true });
    await userEvent.type(box, "đasa");
    expect(await screen.findByText(messages.members.noMatch)).toBeInTheDocument();
    await userEvent.type(box, "x");
    await waitFor(() => expect(listPage).toHaveBeenLastCalledWith(null, 20, "đasax", expect.anything()));
    watch.disconnect();
    expect(screen.queryByRole("table")).toBeNull();
  });
});
