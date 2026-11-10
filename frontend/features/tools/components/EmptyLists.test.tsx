import { render, screen, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";
import { McpServerList } from "../mcp/McpServerList";
import { AppList } from "./AppList";

const empty = async () => ({ items: [], next: null });
vi.mock("../pages", () => ({ appsSource: () => empty, mcpServersSource: () => empty }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn(), push: vi.fn() }) }));

const show = (node: React.ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {node}
    </NextIntlClientProvider>,
  );

// The page header owns the one primary action of a tab; an empty state must not repeat it.
describe("Tools empty states", () => {
  it("Apps: the empty state keeps the contract link and has no button", async () => {
    show(<AppList orgId="o1" />);
    await screen.findByRole("heading", { name: messages.tools.empty });
    expect(screen.getByRole("link", { name: messages.tools.contract })).toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: messages.tools.uploadManifest })).toHaveLength(0);
  });
  it("MCP: the empty state explains and has no Add button", async () => {
    show(<McpServerList orgId="o1" />);
    await screen.findByRole("heading", { name: messages.mcp.emptyTitle });
    await waitFor(() => expect(screen.queryAllByRole("button", { name: messages.mcp.add })).toHaveLength(0));
  });
});
