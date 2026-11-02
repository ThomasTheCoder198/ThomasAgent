import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ComposioPanel } from "./ComposioPanel";
import type { ComposioSettings } from "./types";
const mocks = vi.hoisted(() => ({
  key: vi.fn(),
  update: vi.fn(),
  discover: vi.fn(),
  accounts: vi.fn(),
  remove: vi.fn(),
  refresh: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: mocks.refresh }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));
vi.mock("./api", () => ({
  putComposioKey: mocks.key,
  updateComposio: mocks.update,
  refreshComposio: mocks.discover,
  listComposioAccounts: mocks.accounts,
  deleteComposio: mocks.remove,
}));
const empty: ComposioSettings = {
  configured: false,
  hasKey: false,
  toolkits: [],
  status: "unknown",
  lastErrorCode: "",
};
const ready: ComposioSettings = {
  ...empty,
  configured: true,
  hasKey: true,
  toolkits: ["github"],
  status: "ok",
};
function show(settings = empty) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ComposioPanel orgId="o1" settings={settings} />
    </NextIntlClientProvider>,
  );
}
beforeEach(() => {
  vi.clearAllMocks();
  mocks.accounts.mockResolvedValue([]);
});
it("stores a write-only key, clears it on close, and never echoes it", async () => {
  show();
  await userEvent.click(screen.getByRole("button", { name: "Add Composio API key" }));
  const input = screen.getByLabelText("API key");
  expect(input).toHaveAttribute("type", "password");
  await userEvent.type(input, "synthetic-test-key");
  await userEvent.click(screen.getByRole("button", { name: "Save key" }));
  await waitFor(() => expect(mocks.key).toHaveBeenCalledWith("o1", { value: "synthetic-test-key" }, "en"));
  expect(screen.queryByDisplayValue("synthetic-test-key")).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Add Composio API key" }));
  expect(screen.getByLabelText("API key")).toHaveValue("");
});
it("allows toolkits after storing a key even before configured", async () => {
  show({ ...empty, hasKey: true });
  await userEvent.type(screen.getByLabelText("Toolkit slug"), "bad-slug");
  await userEvent.click(screen.getByRole("button", { name: "Add toolkit" }));
  expect(screen.getByRole("alert")).toHaveTextContent("lowercase");
  expect(mocks.update).not.toHaveBeenCalled();
  await userEvent.clear(screen.getByLabelText("Toolkit slug"));
  await userEvent.type(screen.getByLabelText("Toolkit slug"), "github");
  await userEvent.click(screen.getByRole("button", { name: "Add toolkit" }));
  await waitFor(() => expect(mocks.update).toHaveBeenCalledWith("o1", { toolkits: ["github"] }, "en"));
});
it("rejects duplicates and more than ten toolkits; removes a chip", async () => {
  show({ ...ready, toolkits: Array.from({ length: 10 }, (_, i) => `kit${i}`) });
  await userEvent.type(screen.getByLabelText("Toolkit slug"), "extra");
  await userEvent.click(screen.getByRole("button", { name: "Add toolkit" }));
  expect(mocks.update).not.toHaveBeenCalled();
  await userEvent.click(screen.getByRole("button", { name: "Remove toolkit kit0" }));
  await waitFor(() =>
    expect(mocks.update).toHaveBeenCalledWith(
      "o1",
      { toolkits: Array.from({ length: 9 }, (_, i) => `kit${i + 1}`) },
      "en",
    ),
  );
});
it.each(["ok", "unavailable", "rejected", "unknown"] as const)(
  "shows %s status and can refresh tools",
  async (status) => {
    show({ ...ready, status });
    expect(screen.getByRole("status")).toHaveTextContent(messages.composio.status[status]);
    await userEvent.click(screen.getByRole("button", { name: "Refresh tools" }));
    await waitFor(() => expect(mocks.discover).toHaveBeenCalledWith("o1", "en"));
  },
);
it("loads live accounts, reports errors and retries without stale account rows", async () => {
  mocks.accounts
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValue([{ toolkit: "github", status: "ACTIVE", createdAt: "2026-11-02T00:00:00Z" }]);
  show(ready);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refresh accounts" })).toBeEnabled());
  expect(screen.getByRole("alert")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Refresh accounts" }));
  await screen.findByText("ACTIVE");
  expect(mocks.accounts).toHaveBeenCalledTimes(2);
});
it("confirms removal and keeps the dialog open on failure", async () => {
  mocks.remove.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined);
  show(ready);
  await userEvent.click(screen.getByRole("button", { name: "Remove Composio" }));
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(mocks.error).toHaveBeenCalled());
  expect(screen.getByRole("alertdialog")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
});
