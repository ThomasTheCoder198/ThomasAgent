import { render, screen, waitFor } from "@testing-library/react";
import defaultUser from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ComposioPanel } from "./ComposioPanel";
import type { ComposioSettings } from "./types";
// Per-keystroke delays make typing time out under full-suite load; the tests need no pacing.
const userEvent = defaultUser.setup({ delay: null });
const mocks = vi.hoisted(() => ({
  update: vi.fn(),
  discover: vi.fn(),
  accounts: vi.fn(),
  tools: vi.fn(),
  remove: vi.fn(),
  refresh: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: mocks.refresh }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));
vi.mock("./api", () => ({
  updateComposio: mocks.update,
  refreshComposio: mocks.discover,
  deleteComposio: mocks.remove,
}));
vi.mock("../pages", () => ({
  composioAccountsSource: () => mocks.accounts,
  composioToolsSource: () => mocks.tools,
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
      <ComposioPanel orgId="o1" settings={settings} renderKey="k" />
    </NextIntlClientProvider>,
  );
}
beforeEach(() => {
  vi.clearAllMocks();
  mocks.accounts.mockResolvedValue({ items: [], next: null });
  mocks.tools.mockResolvedValue({ items: [], next: null });
});
it("shows the platform notice and no key input when unconfigured", () => {
  show();
  expect(screen.getByText(messages.composio.unconfigured)).toBeInTheDocument();
  expect(screen.queryByLabelText("API key")).not.toBeInTheDocument();
  expect(screen.queryByLabelText("Toolkit slug")).not.toBeInTheDocument();
  expect(mocks.accounts).not.toHaveBeenCalled();
});
it("allows toolkits after storing a key even before configured", async () => {
  show({ ...empty, configured: true, hasKey: true });
  await userEvent.type(screen.getByLabelText("Toolkit slug"), "bad-slug");
  await userEvent.click(screen.getByRole("button", { name: "Add toolkit" }));
  expect(screen.getByRole("alert")).toHaveTextContent("lowercase");
  expect(mocks.update).not.toHaveBeenCalled();
  await userEvent.clear(screen.getByLabelText("Toolkit slug"));
  await userEvent.type(screen.getByLabelText("Toolkit slug"), "github");
  await userEvent.click(screen.getByRole("button", { name: "Add toolkit" }));
  await waitFor(() => expect(mocks.update).toHaveBeenCalledWith("o1", { toolkits: ["github"] }, "en"));
});
it("marks the toolkit slug required with a legend", () => {
  show({ ...empty, configured: true, hasKey: true });
  expect(screen.getByLabelText("Toolkit slug")).toBeRequired();
  expect(screen.getByText(messages.common.requiredLegend)).toBeInTheDocument();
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
    expect(screen.getByText(messages.composio.status[status])).toHaveAttribute("role", "status");
    await userEvent.click(screen.getByRole("button", { name: "Refresh tools" }));
    await waitFor(() => expect(mocks.discover).toHaveBeenCalledWith("o1", "en"));
  },
);
it("pages live accounts, retries a failed page and reloads on Refresh accounts", async () => {
  const account = (toolkit: string) => ({ toolkit, status: "ACTIVE", createdAt: "2026-11-02T00:00:00Z" });
  mocks.accounts
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ items: ["a", "b", "c", "d", "e"].map(account), next: "5" })
    .mockResolvedValueOnce({ items: [account("f")], next: null });
  show(ready);
  expect(await screen.findByRole("alert")).toHaveTextContent("Could not load");
  await userEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findAllByText("ACTIVE")).toHaveLength(5);
  await userEvent.click(screen.getByRole("button", { name: "Next page" }));
  expect(await screen.findByText("f")).toBeInTheDocument();
  expect(mocks.accounts.mock.calls.map((call) => call[0])).toEqual([null, null, "5"]);
});
it("shows the platform notice and toolkits, with no key input", () => {
  show(ready);
  expect(screen.getByText(messages.composio.platformConfigured)).toBeInTheDocument();
  expect(screen.queryByLabelText("API key")).not.toBeInTheDocument();
  expect(screen.getByLabelText("Toolkit slug")).toBeInTheDocument();
});
it("confirms removal and keeps the dialog open on failure", async () => {
  mocks.remove.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined);
  show(ready);
  await userEvent.click(screen.getByRole("button", { name: messages.composio.removeComposio }));
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(mocks.error).toHaveBeenCalled());
  expect(screen.getByRole("alertdialog")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "Remove" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
});
