import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import messages from "@/messages/en.json";

import type { GoogleConnection, KbSource } from "../contract";
import { GoogleConnectionBody } from "./GoogleConnectCard";
import { GoogleSources } from "./GoogleSources";

vi.mock("@/components/Orb", () => ({ Orb: () => null }));
const notify = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), problem: vi.fn(), error: vi.fn() }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));
const api = vi.hoisted(() => ({
  fetchGoogleConnection: vi.fn(),
  startGoogleAuth: vi.fn(),
  disconnectGoogle: vi.fn(),
  fetchPickerConfig: vi.fn(),
  listKbSources: vi.fn(),
  addKbSource: vi.fn(),
  syncKbSource: vi.fn(),
  deleteKbSource: vi.fn(),
}));
vi.mock("../api", () => api);

const connected: GoogleConnection = {
  configured: true,
  status: "connected",
  email: "owner@example.com",
  connectedAt: "2026-11-20T08:00:00Z",
};
const source = (id: string, change: Partial<KbSource> = {}): KbSource => ({
  id,
  kbId: "k1",
  kind: "google_doc",
  driveFileId: `drive-${id}`,
  name: `Doc ${id}`,
  fileId: null,
  status: "ready",
  errorCode: null,
  modifiedTime: "2026-11-21T08:00:00Z",
  lastSyncedAt: "2026-11-21T09:00:00Z",
  ...change,
});

const intl = (ui: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages} timeZone="UTC">
      {ui}
    </NextIntlClientProvider>,
  );

beforeEach(() => {
  Object.values(api).forEach((m) => m.mockReset());
  Object.values(notify).forEach((m) => m.mockReset());
  api.fetchGoogleConnection.mockResolvedValue(connected);
  api.listKbSources.mockResolvedValue([]);
  delete window.google;
});

describe("GoogleConnectionBody (Connectors tab)", () => {
  it("connect opens the popup synchronously, sends it to Google, and refreshes on the callback message", async () => {
    api.fetchGoogleConnection.mockResolvedValueOnce({
      ...connected,
      status: "none",
      email: null,
      connectedAt: null,
    });
    api.startGoogleAuth.mockResolvedValue({
      authorizationUrl: "https://accounts.google.com/o/oauth2/auth?x=1",
    });
    const popup = { closed: false, close: vi.fn(), location: { href: "about:blank" } };
    const open = vi.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
    intl(<GoogleConnectionBody orgId="o1" />);
    await userEvent.click(await screen.findByRole("button", { name: "Connect Google" }));
    expect(open).toHaveBeenCalledWith("about:blank", expect.any(String), expect.any(String));
    await waitFor(() => expect(popup.location.href).toBe("https://accounts.google.com/o/oauth2/auth?x=1"));
    expect(screen.getByRole("button", { name: /Waiting for Google/ })).toBeDisabled();
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          origin: window.location.origin,
          data: { type: "google-connected", status: "connected" },
        }),
      );
    });
    expect(notify.success).toHaveBeenCalledWith("Google connected");
    await waitFor(() => expect(screen.getByText("owner@example.com")).toBeInTheDocument());
    expect(api.fetchGoogleConnection).toHaveBeenCalledTimes(2);
  });

  it("a blocked popup leaves a fallback link to Google's sign-in", async () => {
    api.fetchGoogleConnection.mockResolvedValueOnce({
      ...connected,
      status: "none",
      email: null,
      connectedAt: null,
    });
    api.startGoogleAuth.mockResolvedValue({ authorizationUrl: "https://accounts.google.com/x" });
    vi.spyOn(window, "open").mockReturnValue(null);
    intl(<GoogleConnectionBody orgId="o1" />);
    await userEvent.click(await screen.findByRole("button", { name: "Connect Google" }));
    expect(await screen.findByRole("link", { name: "Open the Google sign-in page" })).toHaveAttribute(
      "href",
      "https://accounts.google.com/x",
    );
  });

  it("disconnect asks first, names the account, then toasts", async () => {
    api.disconnectGoogle.mockResolvedValue(undefined);
    intl(<GoogleConnectionBody orgId="o1" />);
    await userEvent.click(await screen.findByRole("button", { name: "Disconnect" }));
    const dialog = await screen.findByRole("alertdialog");
    expect(within(dialog).getByText(/owner@example.com/)).toBeInTheDocument();
    expect(api.disconnectGoogle).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Disconnect" }));
    await waitFor(() => expect(notify.success).toHaveBeenCalledWith("Google disconnected"));
    expect(api.disconnectGoogle).toHaveBeenCalledWith("o1", "en");
  });

  it("not configured: explains why and disables Connect", async () => {
    api.fetchGoogleConnection.mockResolvedValueOnce({
      configured: false,
      status: "none",
      email: null,
      connectedAt: null,
    });
    intl(<GoogleConnectionBody orgId="o1" />);
    const button = await screen.findByRole("button", { name: "Connect Google" });
    expect(button).toBeDisabled();
    expect(button).toHaveAccessibleDescription(messages.google.notConfigured);
  });

  it("revoked: says so and offers to reconnect", async () => {
    api.fetchGoogleConnection.mockResolvedValueOnce({ ...connected, status: "revoked" });
    intl(<GoogleConnectionBody orgId="o1" />);
    expect(await screen.findByText("Needs reconnecting")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reconnect Google" })).toBeEnabled();
  });
});

describe("GoogleSources (KB page)", () => {
  it("shows each source's status with Sync again, and Reconnect Google on an auth_required row", async () => {
    api.listKbSources.mockResolvedValue([
      source("a", { status: "syncing" }),
      source("b", { status: "ready", kind: "google_sheet" }),
      source("c", { status: "failed", errorCode: ErrorCode.GOOGLE_FILE_NOT_SUPPORTED }),
      source("d", { status: "auth_required" }),
    ]);
    api.syncKbSource.mockResolvedValue(undefined);
    intl(<GoogleSources orgId="o1" kbId="k1" />);
    const list = await screen.findByRole("list", { name: "Google sources of the KB" });
    const rows = within(list).getAllByRole("listitem");
    expect(rows.map((r) => within(r).getByTestId("source-status").textContent)).toEqual([
      "Syncing",
      "Synced",
      "Failed",
      "Needs reconnecting",
    ]);
    expect(within(rows[2]!).getByText(ErrorCode.GOOGLE_FILE_NOT_SUPPORTED)).toBeInTheDocument();
    expect(within(rows[3]!).getByRole("button", { name: "Reconnect Google" })).toBeInTheDocument();
    await userEvent.click(within(rows[1]!).getByRole("button", { name: "Options for Doc b" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Sync again" }));
    await waitFor(() => expect(api.syncKbSource).toHaveBeenCalledWith("o1", "k1", "b", "en"));
    expect(notify.info).toHaveBeenCalledWith("Syncing Doc b");
  });

  it("reconnecting from an auth_required row reads the sources again", async () => {
    api.listKbSources
      .mockResolvedValueOnce([source("d", { status: "auth_required" })])
      .mockResolvedValueOnce([source("d", { status: "ready" })]);
    api.startGoogleAuth.mockResolvedValue({ authorizationUrl: "https://accounts.google.com/x" });
    const popup = { closed: false, close: vi.fn(), location: { href: "about:blank" } };
    vi.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
    intl(<GoogleSources orgId="o1" kbId="k1" />);
    await userEvent.click(await screen.findByRole("button", { name: "Reconnect Google" }));
    await waitFor(() => expect(popup.location.href).toBe("https://accounts.google.com/x"));
    act(() => {
      window.dispatchEvent(
        new MessageEvent("message", {
          origin: window.location.origin,
          data: { type: "google-connected", status: "connected" },
        }),
      );
    });
    await waitFor(() => expect(screen.getByTestId("source-status")).toHaveTextContent("Synced"));
    expect(api.listKbSources).toHaveBeenCalledTimes(2);
  });

  it("adding a file that is not a Doc or Sheet shows the refusal", async () => {
    api.fetchPickerConfig.mockResolvedValue({
      apiKey: "k",
      appId: "app",
      clientId: "c",
      accessToken: "t",
      expiresAt: "2999-01-01T00:00:00Z",
    });
    const refusal = new ApiError(ErrorCode.GOOGLE_FILE_NOT_SUPPORTED, "x", 422);
    api.addKbSource.mockRejectedValue(refusal);
    window.google = { picker: fakePicker("slides-file") };
    intl(<GoogleSources orgId="o1" kbId="k1" />);
    await userEvent.click(await screen.findByRole("button", { name: "Add from Google" }));
    await waitFor(() => expect(api.addKbSource).toHaveBeenCalledWith("o1", "k1", "slides-file", "en"));
    await waitFor(() =>
      expect(notify.problem).toHaveBeenCalledWith("Only Google Docs and Sheets are supported"),
    );
  });

  it("not connected: links to Connectors and holds the Add button with that reason", async () => {
    api.fetchGoogleConnection.mockResolvedValue({
      ...connected,
      status: "none",
      email: null,
      connectedAt: null,
    });
    intl(<GoogleSources orgId="o1" kbId="k1" />);
    const link = await screen.findByRole("link", { name: "Open Connectors" });
    expect(link).toHaveAttribute("href", "/orgs/o1/knowledge-bases?tab=connectors");
    expect(screen.getByRole("button", { name: "Add from Google" })).toBeDisabled();
  });

  it("is hidden when Google is not configured and the KB has no sources", async () => {
    api.fetchGoogleConnection.mockResolvedValue({
      configured: false,
      status: "none",
      email: null,
      connectedAt: null,
    });
    const { container } = intl(<GoogleSources orgId="o1" kbId="k1" />);
    await waitFor(() => expect(api.listKbSources).toHaveBeenCalled());
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});

/** A stand-in for Google's Picker that picks `id` as soon as it is shown. */
function fakePicker(id: string) {
  class Builder {
    private callback: (r: { action: string; docs?: { id: string }[] }) => void = () => {};
    addView() {
      return this;
    }
    setOAuthToken() {
      return this;
    }
    setDeveloperKey() {
      return this;
    }
    setAppId() {
      return this;
    }
    setLocale() {
      return this;
    }
    setCallback(cb: (r: { action: string; docs?: { id: string }[] }) => void) {
      this.callback = cb;
      return this;
    }
    build() {
      return { setVisible: () => this.callback({ action: "picked", docs: [{ id }] }) };
    }
  }
  class DocsView {
    setMimeTypes() {
      return this;
    }
  }
  return {
    PickerBuilder: Builder,
    DocsView,
    ViewId: { DOCS: "all" },
    Action: { PICKED: "picked", CANCEL: "cancel" },
  };
}

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
