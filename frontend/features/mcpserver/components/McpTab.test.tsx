import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { McpKey } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import en from "@/messages/en.json";

import { McpTab } from "./McpTab";

const listMcpKeys = vi.fn();
const createMcpKey = vi.fn();
const updateMcpKey = vi.fn();
const revokeMcpKey = vi.fn();
vi.mock("../api", () => ({
  listMcpKeys: (...a: unknown[]) => listMcpKeys(...a),
  createMcpKey: (...a: unknown[]) => createMcpKey(...a),
  updateMcpKey: (...a: unknown[]) => updateMcpKey(...a),
  revokeMcpKey: (...a: unknown[]) => revokeMcpKey(...a),
}));
const notify = { success: vi.fn(), error: vi.fn(), problem: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ENDPOINT = "https://mcp.test/mcp/v1/agents/a1";
const key = (over: Partial<McpKey> = {}): McpKey => ({
  id: "k1",
  name: "Claude Code của An",
  keyPrefix: "mcp_4Fk9",
  status: "active",
  ratePerMinute: 30,
  dailyCapUsd: 5,
  expiresAt: null,
  lastUsedAt: "2026-11-16T08:00:00Z",
  callsToday: 42,
  spendTodayUsd: 0.4312,
  createdAt: "2026-11-01T00:00:00Z",
  ...over,
});
const active = key();
const revoked = key({ id: "k2", name: "Thử nghiệm cũ", keyPrefix: "mcp_9pLm", status: "revoked" });

const page = (items: McpKey[], serverEnabled = true) => ({
  items,
  endpointUrl: ENDPOINT,
  serverEnabled,
  nextCursor: null,
});

function mount() {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <McpTab orgId="o1" agentId="a1" agentName="Trợ lý Nhân sự" />
    </NextIntlClientProvider>,
  );
}

beforeEach(() => {
  vi.resetAllMocks();
  listMcpKeys.mockResolvedValue(page([active, revoked]));
});

describe("McpTab", () => {
  it("renders the address, the intro and the keys", async () => {
    mount();
    expect(screen.getByText("Expose this Agent to outside apps as an MCP server.")).toBeVisible();
    expect(await screen.findByText(ENDPOINT)).toBeVisible();
    const table = screen.getByRole("table", { name: "Access keys" });
    expect(within(table).getByText("Claude Code của An")).toBeVisible();
    expect(within(table).getByText("mcp_4Fk9…")).toBeVisible();
    expect(within(table).getByText("Active")).toBeVisible();
    expect(within(table).getByText("Revoked")).toBeVisible();
    // The Claude Code command carries the server name from the Agent and a placeholder for the key.
    expect(screen.getByText(/claude mcp add --transport http tro-ly-nhan-su .*Bearer <key>/)).toBeVisible();
    // A revoked key has no menu.
    expect(screen.getByRole("button", { name: "Actions for key Claude Code của An" })).toBeVisible();
    expect(screen.queryByRole("button", { name: "Actions for key Thử nghiệm cũ" })).toBeNull();
  });

  it("shows the secret once with the command, and closes only through the confirm button", async () => {
    createMcpKey.mockResolvedValue({
      key: key({ id: "k3", name: "Partner app", keyPrefix: "mcp_7Hq2" }),
      secret: "mcp_7Hq2Lx9vB3nK8sTzR4wYc1JdPfGm6aUe",
      endpointUrl: ENDPOINT,
    });
    mount();
    await screen.findByText(ENDPOINT);
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await userEvent.type(screen.getByRole("textbox", { name: /^Name/ }), "Partner app");
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create key" }));

    const reveal = await screen.findByRole("dialog", { name: "Key created" });
    expect(createMcpKey).toHaveBeenCalledWith(
      "o1",
      "a1",
      { name: "Partner app", ratePerMinute: null, dailyCapUsd: null, expiresAt: null },
      "en",
    );
    expect(within(reveal).getByText("mcp_7Hq2Lx9vB3nK8sTzR4wYc1JdPfGm6aUe")).toBeVisible();
    expect(within(reveal).getByText(/Bearer mcp_7Hq2Lx9vB3nK8sTzR4wYc1JdPfGm6aUe/)).toBeVisible();
    expect(within(reveal).queryByRole("button", { name: "Close" })).toBeNull();

    // Escape and an outside press do nothing.
    await userEvent.keyboard("{Escape}");
    expect(screen.getByRole("dialog", { name: "Key created" })).toBeVisible();
    fireEvent.pointerDown(document.body);
    fireEvent.click(document.body);
    expect(screen.getByRole("dialog", { name: "Key created" })).toBeVisible();

    await userEvent.click(within(reveal).getByRole("button", { name: "I saved the key" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    // The new key is in the table and the secret is gone from the page.
    expect(screen.getByText("Partner app")).toBeVisible();
    expect(screen.queryByText(/mcp_7Hq2Lx9v/)).toBeNull();
  });

  it("refuses a bad draft before calling core", async () => {
    mount();
    await screen.findByText(ENDPOINT);
    await userEvent.click(screen.getByRole("button", { name: "Create key" }));
    await userEvent.type(screen.getByRole("textbox", { name: /^Calls per minute/ }), "601");
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create key" }));
    expect(screen.getByText("Enter a key name.")).toBeVisible();
    expect(screen.getByText("Enter a whole number from 1 to 600.")).toBeVisible();
    expect(createMcpKey).not.toHaveBeenCalled();
  });

  it("asks before revoking, stays open on failure, then toasts success", async () => {
    revokeMcpKey.mockRejectedValueOnce(new ApiError(ErrorCode.INTERNAL_ERROR, "boom", 500));
    revokeMcpKey.mockResolvedValueOnce({ ...active, status: "revoked" });
    mount();
    await screen.findByText(ENDPOINT);
    await userEvent.click(screen.getByRole("button", { name: "Actions for key Claude Code của An" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Revoke" }));

    const dialog = await screen.findByRole("alertdialog", { name: /Revoke key "Claude Code của An"\?/ });
    expect(revokeMcpKey).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Revoke key" }));
    await waitFor(() => expect(notify.error).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("alertdialog")).toBeVisible();

    await userEvent.click(within(dialog).getByRole("button", { name: "Revoke key" }));
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(revokeMcpKey).toHaveBeenLastCalledWith("o1", "a1", "k1", "en");
    expect(notify.success).toHaveBeenCalledWith("Key revoked");
    expect(screen.getAllByText("Revoked")).toHaveLength(2);
  });

  it("edits a key and sends only the change", async () => {
    updateMcpKey.mockResolvedValue({ ...active, name: "Renamed" });
    mount();
    await screen.findByText(ENDPOINT);
    await userEvent.click(screen.getByRole("button", { name: "Actions for key Claude Code của An" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Edit" }));
    const name = screen.getByRole("textbox", { name: /^Name/ });
    await userEvent.clear(name);
    await userEvent.type(name, "Renamed");
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(updateMcpKey).toHaveBeenCalledWith("o1", "a1", "k1", { name: "Renamed" }, "en");
    expect(screen.getByText("Renamed")).toBeVisible();
  });

  it("disables Create with the reason while the MCP server is off", async () => {
    listMcpKeys.mockResolvedValue(page([active], false));
    mount();
    const create = await screen.findByRole("button", { name: "Create key" });
    expect(create).toBeDisabled();
    const reason = "Keys cannot be created while the MCP server is turned off on this system.";
    expect(screen.getByText(reason)).toBeVisible();
    expect(create).toHaveAccessibleDescription(reason);
    expect(screen.getByText(/turned off on this system, so the address/)).toBeVisible();
  });

  it("says so in one line when there are no keys", async () => {
    listMcpKeys.mockResolvedValue(page([]));
    mount();
    expect(
      await screen.findByText("No keys yet. Create the first key to let an outside app call this Agent."),
    ).toBeVisible();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("shows the request id with Retry when loading fails, and recovers", async () => {
    listMcpKeys.mockRejectedValueOnce(
      new ApiError(ErrorCode.INTERNAL_ERROR, "Core is down", 500, undefined, "req_abc123"),
    );
    mount();
    expect(await screen.findByText("Could not load MCP keys.")).toBeVisible();
    expect(screen.getByText("req_abc123")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText(ENDPOINT)).toBeVisible();
  });

  it("pages above ten keys", async () => {
    const many = Array.from({ length: 12 }, (_, i) => key({ id: `k${i}`, name: `Caller ${i}` }));
    listMcpKeys.mockResolvedValue(page(many));
    mount();
    await screen.findByText("Caller 0");
    expect(screen.queryByText("Caller 11")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Next page" }));
    expect(screen.getByText("Caller 11")).toBeVisible();
    expect(screen.queryByText("Caller 0")).toBeNull();
  });
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
