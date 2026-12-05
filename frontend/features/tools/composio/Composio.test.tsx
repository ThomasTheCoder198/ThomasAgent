import { act, render, screen, waitFor, within } from "@testing-library/react";
import defaultUser from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, expect, it, vi } from "vitest";
import messages from "@/messages/en.json";
import { ComposioPanel } from "./ComposioPanel";
import { COMPOSIO_CONNECTED_MESSAGE, COMPOSIO_CONNECT_WINDOW_MS, COMPOSIO_STATE_POLL_MS } from "./constants";
import type { ComposioSettings, ComposioToolkit } from "./types";
// Per-keystroke delays make typing time out under full-suite load; the tests need no pacing.
const userEvent = defaultUser.setup({ delay: null });
const mocks = vi.hoisted(() => ({
  discover: vi.fn(),
  tools: vi.fn(),
  refresh: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
  connect: vi.fn(),
  status: vi.fn(),
  disconnect: vi.fn(),
  catalog: vi.fn(),
  fetcher: vi.fn(),
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: mocks.refresh }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: mocks.success, error: mocks.error }) }));
vi.mock("./api", () => ({
  refreshComposio: mocks.discover,
  connectToolkit: mocks.connect,
  getToolkitStatus: mocks.status,
  disconnectToolkit: mocks.disconnect,
}));
vi.mock("../pages", () => ({
  composioToolsSource: () => mocks.tools,
  composioToolkitsFetcher: (...args: unknown[]) => {
    mocks.fetcher(...args);
    return mocks.catalog;
  },
}));
const empty: ComposioSettings = {
  configured: false,
  hasKey: false,
  toolkits: [],
  status: "unknown",
  lastErrorCode: "",
  maxToolkits: 50,
};
const ready: ComposioSettings = {
  ...empty,
  configured: true,
  hasKey: true,
  toolkits: ["github"],
  status: "ok",
};
const toolkit = (slug: string, over: Partial<ComposioToolkit> = {}): ComposioToolkit => ({
  slug,
  name: slug.toUpperCase(),
  description: `About ${slug}`,
  categories: [],
  authType: "oauth",
  state: "available",
  ...over,
});
const page = (items: ComposioToolkit[], cursor: string | null = null) => ({
  data: items,
  page: { cursor, limit: 20 },
});
function show(settings = ready) {
  return render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ComposioPanel orgId="o1" settings={settings} renderKey="k" />
    </NextIntlClientProvider>,
  );
}
const rowOf = (name: string) => screen.getByText(name).closest("li") as HTMLElement;
function stubPopup() {
  const popup = { closed: false, close: vi.fn(), location: { href: "about:blank" } };
  vi.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
  return popup;
}
beforeEach(() => {
  vi.clearAllMocks();
  vi.restoreAllMocks();
  mocks.tools.mockResolvedValue({ items: [], next: null });
  mocks.catalog.mockResolvedValue(
    page([
      toolkit("gmail"),
      toolkit("github", { state: "connected", accountLabel: "octo@example.test" }),
      toolkit("slack", { state: "needs_reauth" }),
      toolkit("weather", { authType: "none" }),
    ]),
  );
});
it("shows the platform notice and no catalog when unconfigured", () => {
  show(empty);
  expect(screen.getByText(messages.composio.unconfigured)).toBeInTheDocument();
  expect(mocks.catalog).not.toHaveBeenCalled();
});
it("lists toolkits with their state, the shared-accounts note and the enabled count, without any slug input", async () => {
  show();
  expect(await screen.findByText("GMAIL")).toBeInTheDocument();
  expect(screen.queryByText("1 of 50 enabled")).not.toBeInTheDocument();
  expect(screen.getByText(messages.composio.sharedNote)).toBeInTheDocument();
  expect(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" })).toBeInTheDocument();
  const github = within(rowOf("GITHUB"));
  expect(github.getByText("Connected")).toBeInTheDocument();
  expect(github.getByText("octo@example.test")).toBeInTheDocument();
  expect(github.getByRole("button", { name: "Disconnect" })).toBeInTheDocument();
  expect(within(rowOf("SLACK")).getByText("Needs re-auth")).toBeInTheDocument();
  expect(within(rowOf("SLACK")).getByRole("button", { name: "Reconnect" })).toBeInTheDocument();
  expect(within(rowOf("WEATHER")).getByRole("button", { name: "Turn on" })).toBeInTheDocument();
  expect(screen.queryByLabelText(/slug/i)).not.toBeInTheDocument();
});
it("shows capacity near the cap and explains when a new toolkit cannot be enabled", async () => {
  const settings = { ...ready, toolkits: Array.from({ length: 50 }, (_, index) => `toolkit_${index}`) };
  show(settings);
  expect(await screen.findByText("GMAIL")).toBeInTheDocument();
  expect(screen.getByText("50 of 50 enabled")).toBeInTheDocument();
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  expect(mocks.connect).not.toHaveBeenCalled();
  expect(mocks.error).toHaveBeenCalledWith(
    messages.composio.toolkitLimitReached.replace("{count}", "50").replace("{max}", "50"),
  );
});
it("shows the capacity count when the enabled list reaches the notice threshold", async () => {
  const settings = { ...ready, toolkits: Array.from({ length: 40 }, (_, index) => `toolkit_${index}`) };
  show(settings);
  expect(await screen.findByText("GMAIL")).toBeInTheDocument();
  expect(screen.getByText("40 of 50 enabled")).toBeInTheDocument();
});
it("searches by text and switches to the connected scope", async () => {
  show();
  await screen.findByText("GMAIL");
  await userEvent.type(screen.getByLabelText("Search toolkits"), "mail");
  await waitFor(() => expect(mocks.catalog.mock.calls.some((call) => call[2] === "mail")).toBe(true));
  await userEvent.click(screen.getByRole("radio", { name: "Connected" }));
  await waitFor(() =>
    expect(mocks.fetcher).toHaveBeenLastCalledWith("o1", "en", { category: undefined, connected: true }),
  );
  await waitFor(() =>
    expect(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" })).toBeInTheDocument(),
  );
});
it("connects in one click: opens the link in the popup, then shows Connected when the callback page reports back", async () => {
  const popup = stubPopup();
  mocks.connect.mockResolvedValue({
    url: "https://connect.composio.dev/link/x",
    expiresAt: "2026-11-10T10:10:00Z",
  });
  mocks.status.mockResolvedValue({ state: "connected", accountLabel: "me@example.test" });
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  expect(mocks.connect).toHaveBeenCalledWith("o1", "gmail", "en");
  await waitFor(() => expect(popup.location.href).toBe("https://connect.composio.dev/link/x"));
  expect(within(rowOf("GMAIL")).getByRole("status")).toHaveTextContent("Waiting");
  act(() => {
    window.dispatchEvent(
      new MessageEvent("message", {
        origin: window.location.origin,
        source: popup as unknown as MessageEventSource,
        data: { type: COMPOSIO_CONNECTED_MESSAGE },
      }),
    );
  });
  await waitFor(() => expect(within(rowOf("GMAIL")).getByText("Connected")).toBeInTheDocument());
  expect(within(rowOf("GMAIL")).getByText("me@example.test")).toBeInTheDocument();
  expect(mocks.refresh).toHaveBeenCalled();
});
const LINK = { url: "https://connect.composio.dev/link/x", expiresAt: "2026-11-10T10:10:00Z" };
async function startConnectThenClosePopup(statusAtEnd: { state: string }) {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  const popup = stubPopup();
  mocks.connect.mockResolvedValue(LINK);
  mocks.status.mockResolvedValue(statusAtEnd);
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await within(rowOf("GMAIL")).findByRole("status");
  popup.closed = true;
  await act(async () => {
    await vi.advanceTimersByTimeAsync(COMPOSIO_STATE_POLL_MS);
  });
}
it("withdraws the toolkit when the popup closes without an account", async () => {
  await startConnectThenClosePopup({ state: "available" });
  await waitFor(() => expect(mocks.disconnect).toHaveBeenCalledWith("o1", "gmail", "en"));
  await waitFor(() => expect(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" })).toBeEnabled());
  expect(mocks.refresh).toHaveBeenCalled();
  vi.useRealTimers();
});
it("never withdraws a toolkit that has an account when the popup closes", async () => {
  await startConnectThenClosePopup({ state: "needs_reauth" });
  await waitFor(() => expect(within(rowOf("GMAIL")).getByText("Needs re-auth")).toBeInTheDocument());
  expect(mocks.disconnect).not.toHaveBeenCalled();
  vi.useRealTimers();
});
it("withdraws the toolkit when the wait times out without an account", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval", "Date"] });
  stubPopup();
  mocks.connect.mockResolvedValue(LINK);
  mocks.status.mockResolvedValue({ state: "available" });
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await within(rowOf("GMAIL")).findByRole("status");
  await act(async () => {
    await vi.advanceTimersByTimeAsync(COMPOSIO_CONNECT_WINDOW_MS + COMPOSIO_STATE_POLL_MS);
  });
  await waitFor(() => expect(mocks.disconnect).toHaveBeenCalledWith("o1", "gmail", "en"));
  vi.useRealTimers();
});
it("withdraws on Cancel only when the live state has no account", async () => {
  stubPopup();
  mocks.connect.mockResolvedValue(LINK);
  mocks.status.mockResolvedValue({ state: "available" });
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await userEvent.click(await within(rowOf("GMAIL")).findByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(mocks.disconnect).toHaveBeenCalledWith("o1", "gmail", "en"));

  mocks.disconnect.mockClear();
  mocks.status.mockResolvedValue({ state: "connected" });
  await waitFor(() => expect(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" })).toBeEnabled());
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await userEvent.click(await within(rowOf("GMAIL")).findByRole("button", { name: "Cancel" }));
  await waitFor(() => expect(mocks.status).toHaveBeenCalledTimes(2));
  expect(mocks.disconnect).not.toHaveBeenCalled();
});
it("ignores a message from another origin", async () => {
  const popup = stubPopup();
  mocks.connect.mockResolvedValue({
    url: "https://connect.composio.dev/link/x",
    expiresAt: "2026-11-10T10:10:00Z",
  });
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await within(rowOf("GMAIL")).findByRole("status");
  act(() => {
    window.dispatchEvent(
      new MessageEvent("message", {
        origin: window.location.origin,
        source: {} as MessageEventSource,
        data: { type: COMPOSIO_CONNECTED_MESSAGE },
      }),
    );
    window.dispatchEvent(
      new MessageEvent("message", {
        origin: "https://evil.example.test",
        source: popup as unknown as MessageEventSource,
        data: { type: COMPOSIO_CONNECTED_MESSAGE },
      }),
    );
  });
  expect(mocks.status).not.toHaveBeenCalled();
});
it("turns on a toolkit that needs no account without waiting for a window", async () => {
  const open = vi.spyOn(window, "open");
  mocks.connect.mockResolvedValue({ state: "enabled" });
  show();
  await screen.findByText("WEATHER");
  await userEvent.click(within(rowOf("WEATHER")).getByRole("button", { name: "Turn on" }));
  await waitFor(() => expect(within(rowOf("WEATHER")).getByText("On")).toBeInTheDocument());
  expect(within(rowOf("WEATHER")).getByRole("button", { name: "Turn off" })).toBeInTheDocument();
  expect(open).not.toHaveBeenCalled();
});
it("closes the popup and reports a failed Connect, such as a full list", async () => {
  const popup = stubPopup();
  mocks.connect.mockRejectedValue(new Error("limit"));
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  await waitFor(() => expect(mocks.error).toHaveBeenCalled());
  expect(popup.close).toHaveBeenCalled();
  expect(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" })).toBeEnabled();
});
it("offers the link to open when the browser blocked the popup", async () => {
  vi.spyOn(window, "open").mockReturnValue(null);
  mocks.connect.mockResolvedValue({
    url: "https://connect.composio.dev/link/x",
    expiresAt: "2026-11-10T10:10:00Z",
  });
  show();
  await screen.findByText("GMAIL");
  await userEvent.click(within(rowOf("GMAIL")).getByRole("button", { name: "Connect" }));
  const link = await screen.findByRole("link", { name: "Open sign-in page" });
  expect(link).toHaveAttribute("href", "https://connect.composio.dev/link/x");
  expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
});
it("confirms a disconnect in a destructive dialog and keeps it open when it fails", async () => {
  mocks.disconnect.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined);
  show();
  await screen.findByText("GITHUB");
  await userEvent.click(within(rowOf("GITHUB")).getByRole("button", { name: "Disconnect" }));
  const dialog = screen.getByRole("alertdialog");
  await userEvent.click(within(dialog).getByRole("button", { name: "Disconnect" }));
  await waitFor(() => expect(mocks.error).toHaveBeenCalled());
  expect(screen.getByRole("alertdialog")).toBeInTheDocument();
  await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Disconnect" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  expect(mocks.disconnect).toHaveBeenCalledWith("o1", "github", "en");
  expect(within(rowOf("GITHUB")).getByRole("button", { name: "Connect" })).toBeInTheDocument();
});
it.each(["unavailable", "rejected"] as const)("reports the %s status as an alert", (status) => {
  show({ ...ready, status });
  expect(screen.getByRole("alert")).toHaveTextContent(messages.composio.status[status]);
});
it.each(["ok", "unknown"] as const)(
  "says nothing about the platform when the status is %s, and can refresh tools",
  async (status) => {
    show({ ...ready, status });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Remove/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Refresh tools" }));
    await waitFor(() => expect(mocks.discover).toHaveBeenCalledWith("o1", "en"));
  },
);
it("gives a meta tool its readable title and summary, keeping the model's name beside it", async () => {
  mocks.tools.mockResolvedValue({
    items: [
      {
        id: "t1",
        name: "COMPOSIO_SEARCH_TOOLS",
        modelName: "COMPOSIO_SEARCH_TOOLS",
        description: "Model-facing text",
        policy: "auto",
        source: "composio",
      },
    ],
    next: null,
  });
  show();
  expect(
    await screen.findByRole("heading", { name: messages.composio.meta.COMPOSIO_SEARCH_TOOLS.title }),
  ).toBeVisible();
  expect(screen.getByText(messages.composio.meta.COMPOSIO_SEARCH_TOOLS.summary)).toBeVisible();
  expect(screen.getByText("COMPOSIO_SEARCH_TOOLS")).toBeVisible();
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
