import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi, beforeEach } from "vitest";

import messages from "@/messages/en.json";
import { DeleteOrgDialog } from "./DeleteOrgDialog";
import { OrgStatusLine } from "./OrgStatusDot";
import type { Organization } from "./contract";

const mocks = vi.hoisted(() => ({
  remove: vi.fn(),
  page: vi.fn(),
  refresh: vi.fn(),
  replace: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));
vi.mock("./api", () => ({ deleteOrganization: mocks.remove, listOrganizationsPage: () => mocks.page }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: mocks.refresh, replace: mocks.replace }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));

const org: Organization = {
  id: "org-a",
  name: "Exact name",
  ragxStatus: "ready",
  ragxErrorCode: null,
  deletedAt: null,
  purgeAfter: null,
  purgeStartedAt: null,
  deleteRetentionSeconds: 604800,
  externalParsing: true,
  settingsSynced: true,
  defaultKnowledgeBaseId: null,
  createdAt: "",
  updatedAt: "",
};
function mount() {
  const accepted = vi.fn();
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <DeleteOrgDialog org={org} onAccepted={accepted} />
    </NextIntlClientProvider>,
  );
  return accepted;
}
beforeEach(() => vi.clearAllMocks());

describe("organization deletion", () => {
  it("requires the exact current name before sending DELETE", async () => {
    mount();
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    await userEvent.type(screen.getByLabelText(messages.orgs.deleteConfirmName), "exact name");
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    expect(screen.getByText(messages.orgs.deleteNameMismatch)).toBeInTheDocument();
    expect(mocks.remove).not.toHaveBeenCalled();
    expect(screen.getByText(/restore it for 7 days/)).toBeInTheDocument();
  });
  it("disables actions while pending and switches to an available organization", async () => {
    let finish!: (value: Organization) => void;
    mocks.remove.mockReturnValue(
      new Promise<Organization>((resolve) => {
        finish = resolve;
      }),
    );
    mocks.page.mockResolvedValue({
      data: [{ ...org, id: "other", ragxStatus: "ready" }],
      page: { cursor: null, limit: 5 },
    });
    const accepted = mount();
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    await userEvent.type(screen.getByLabelText(messages.orgs.deleteConfirmName), org.name);
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    expect(screen.getByRole("button", { name: messages.common.cancel })).toBeDisabled();
    expect(mocks.remove).toHaveBeenCalledWith(org.id, org.name, "en");
    await act(async () => finish({ ...org, ragxStatus: "deleting" }));
    await waitFor(() => expect(mocks.replace).toHaveBeenCalledWith("/orgs/other/knowledge-bases"));
    expect(accepted).toHaveBeenCalledOnce();
    expect(mocks.refresh).toHaveBeenCalledOnce();
  });
  it("goes to the chat page, which offers to create one, when no other organization is left", async () => {
    mocks.remove.mockResolvedValue({ ...org, ragxStatus: "deleting" });
    mocks.page.mockResolvedValue({ data: [], page: { cursor: null, limit: 5 } });
    mount();
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    await userEvent.type(screen.getByLabelText(messages.orgs.deleteConfirmName), org.name);
    await userEvent.click(screen.getByRole("button", { name: messages.orgs.delete }));
    await waitFor(() => expect(mocks.replace).toHaveBeenCalledWith("/chat"));
  });
  it("shows the deleting status in switcher rows", () => {
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <OrgStatusLine status="deleting" />
      </NextIntlClientProvider>,
    );
    expect(screen.getByText(messages.orgs.status.deleting)).toBeInTheDocument();
  });
});
