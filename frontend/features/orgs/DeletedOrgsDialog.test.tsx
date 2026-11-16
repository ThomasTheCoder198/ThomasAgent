import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { DeletedOrgsDialog } from "./DeletedOrgsDialog";
import type { Organization } from "./contract";

const mocks = vi.hoisted(() => ({
  page: vi.fn(),
  restore: vi.fn(),
  refresh: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));
vi.mock("./api", () => ({ listOrganizationsPage: () => mocks.page, restoreOrganization: mocks.restore }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: mocks.refresh }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));
const org: Organization = {
  id: "a",
  name: "Restorable",
  externalParsing: true,
  ragxStatus: "ready",
  ragxErrorCode: null,
  settingsSynced: true,
  defaultKnowledgeBaseId: null,
  createdAt: "2026-11-14T00:00:00Z",
  updatedAt: "2026-11-14T00:00:00Z",
  deletedAt: "2026-11-14T00:00:00Z",
  purgeAfter: "2026-12-14T00:00:00Z",
  purgeStartedAt: null,
  deleteRetentionSeconds: 2592000,
};
function mount() {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <DeletedOrgsDialog open onOpenChange={() => {}} />
    </NextIntlClientProvider>,
  );
}
beforeEach(() => {
  vi.clearAllMocks();
  mocks.page.mockResolvedValue({ data: [org], page: { cursor: null, limit: 5 } });
});
describe("deleted organizations", () => {
  it("shows dates and restores with a spinner, notification and refreshed switcher", async () => {
    let finish!: () => void;
    mocks.restore.mockReturnValue(
      new Promise<void>((resolve) => {
        finish = resolve;
      }),
    );
    mount();
    await userEvent.click(await screen.findByRole("button", { name: messages.orgs.restore }));
    expect(screen.getByRole("button", { name: messages.orgs.restore })).toBeDisabled();
    expect(screen.getByText(/Dec 14, 2026/)).toBeInTheDocument();
    finish();
    await waitFor(() => expect(mocks.refresh).toHaveBeenCalledOnce());
    expect(mocks.restore).toHaveBeenCalledWith("a", "en");
    expect(mocks.success).toHaveBeenCalledWith(messages.orgs.restored);
  });
  it("shows a non-actionable purging state", async () => {
    mocks.page.mockResolvedValue({
      data: [{ ...org, purgeStartedAt: org.deletedAt, ragxStatus: "deleting" }],
      page: { cursor: null, limit: 5 },
    });
    mount();
    expect(await screen.findByText(messages.orgs.purging)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: messages.orgs.restore })).not.toBeInTheDocument();
  });
  it("passes a name-taken catalog failure to Sonner and keeps the row", async () => {
    const error = new ApiError(ErrorCode.ORG_NAME_TAKEN, "Name taken", 409, undefined, "req_test");
    mocks.restore.mockRejectedValue(error);
    mount();
    await userEvent.click(await screen.findByRole("button", { name: messages.orgs.restore }));
    await waitFor(() => expect(mocks.error).toHaveBeenCalledWith(error));
    expect(screen.getByText(org.name)).toBeInTheDocument();
    expect(mocks.refresh).not.toHaveBeenCalled();
  });
  it("searches and pages deleted organizations", async () => {
    mocks.page
      .mockResolvedValueOnce({ data: [org], page: { cursor: "next", limit: 5 } })
      .mockResolvedValue({ data: [{ ...org, name: "Second" }], page: { cursor: null, limit: 5 } });
    mount();
    await userEvent.click(await screen.findByRole("button", { name: messages.pager.next }));
    expect(await screen.findByText("Second")).toBeInTheDocument();
    expect(mocks.page).toHaveBeenCalledWith("next", 5, "", expect.any(AbortSignal));
    await userEvent.type(screen.getByRole("searchbox"), "query");
    await waitFor(() =>
      expect(mocks.page).toHaveBeenLastCalledWith(null, 5, "query", expect.any(AbortSignal)),
    );
  });
});
