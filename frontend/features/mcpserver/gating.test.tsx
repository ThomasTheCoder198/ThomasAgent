import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { McpKey } from "@/lib/core/types";
import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { KeysSection } from "./components/KeysSection";

const key = {
  id: "k1",
  name: "Claude Desktop",
  status: "active",
  prefix: "mcp_ab",
  createdAt: "2026-10-10T00:00:00Z",
  expiresAt: null,
  lastUsedAt: null,
} as unknown as McpKey;

const section = (
  <KeysSection
    state={{ status: "ready", data: { items: [key], endpointUrl: "https://x/mcp", serverEnabled: true } }}
    onCreate={vi.fn()}
    onEdit={vi.fn()}
    onRevoke={vi.fn()}
  />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);
const rowMenu = () => screen.queryByRole("button", { name: /Claude Desktop/ });

describe("MCP keys controls", () => {
  it("gives a mcp_keys.read member the table with no create and no row menu", () => {
    render(intl(<AsMember codes={["mcp_keys.read"]}>{section}</AsMember>));
    expect(screen.getByText("Claude Desktop")).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.mcpServer.create })).toBeNull();
    expect(rowMenu()).toBeNull();
  });

  it("offers Edit and Revoke separately by mcp_keys.update and mcp_keys.delete", async () => {
    render(intl(<AsMember codes={["mcp_keys.update"]}>{section}</AsMember>));
    await userEvent.click(
      screen.getByRole("button", { name: messages.mcpServer.rowActions.replace("{name}", "Claude Desktop") }),
    );
    expect(await screen.findByRole("menuitem", { name: messages.mcpServer.edit })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: messages.mcpServer.revoke })).toBeNull();
  });

  it("keeps create for the platform admin", () => {
    render(intl(<AsAdmin>{section}</AsAdmin>));
    expect(screen.getByRole("button", { name: messages.mcpServer.create })).toBeVisible();
  });
});
