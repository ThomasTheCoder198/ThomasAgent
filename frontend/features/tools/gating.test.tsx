import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { AppDetailMetadata, AppTool } from "@/lib/core/types";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { AppDetail } from "./components/AppDetail";
import { ToolRow } from "./components/ToolRow";
import { McpServerDetail } from "./mcp/McpServerDetail";
import type { MCPServer } from "./mcp/types";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn(), replace: vi.fn() }),
  usePathname: () => "/tools",
}));
// The lists load their own pages; only the controls around them are under test.
vi.mock("./components/ToolList", () => ({ ToolList: () => <div /> }));
vi.mock("./components/VersionList", () => ({ VersionList: () => <div /> }));
vi.mock("./components/ToolCallList", () => ({ ToolCallList: () => <div /> }));
vi.mock("./mcp/McpToolList", () => ({ McpToolList: () => <div /> }));
vi.mock("./mcp/McpConnection", () => ({ McpConnection: () => <div data-testid="mcp-connection" /> }));

const tool = {
  id: "t1",
  name: "note",
  modelName: "app_sample_note",
  description: "Note",
  policy: "ask",
  public: false,
  manifestPublic: false,
  readOnly: false,
  idempotent: false,
  timeoutMs: 1000,
  failureMode: "skip",
  inActiveVersion: true,
} as AppTool;
const detail = {
  app: { id: "a1", slug: "sample", name: "Sample", activeVersionId: "v1" },
  audience: "aud",
} as unknown as AppDetailMetadata;
const server = { id: "s1", name: "Docs MCP", slug: "docs" } as unknown as MCPServer;

const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);
const as = (codes: readonly string[], children: React.ReactNode) =>
  render(intl(<AsMember codes={codes}>{children}</AsMember>));
const app = (keys: React.ComponentProps<typeof AppDetail>["keys"]) => (
  <AppDetail orgId="o1" detail={detail} keys={keys} renderKey="k" />
);
const mcp = <McpServerDetail orgId="o1" server={server} renderKey="k" />;

describe("tool row", () => {
  it("shows a tools.read member the policy as text, with no policy control", () => {
    as(["tools.read"], <ToolRow orgId="o1" tool={tool} />);
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.getByText(messages.tools.policies.ask)).toBeVisible();
  });

  it("gives tools.update the policy control", () => {
    as(["tools.update"], <ToolRow orgId="o1" tool={tool} />);
    expect(screen.getAllByRole("radio")).toHaveLength(3);
  });
});

describe("app detail", () => {
  it("gives a reader no upload, no delete and no Connection tab (platform signing keys)", () => {
    as(presetSet("content_editor"), app(null));
    expect(screen.queryByRole("button", { name: messages.tools.uploadManifest })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.tools.delete })).toBeNull();
    expect(screen.queryByRole("tab", { name: messages.tools.tabs.connection })).toBeNull();
    expect(screen.getByRole("tab", { name: messages.tools.tabs.versions })).toBeVisible();
  });

  it("keeps the delete button and the Connection tab for the platform admin", () => {
    render(intl(<AsAdmin>{app({ ok: true, data: { jwksPath: "/j", keys: [] } as never })}</AsAdmin>));
    expect(screen.getByRole("button", { name: messages.tools.uploadManifest })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.tools.delete })).toBeVisible();
    expect(screen.getByRole("tab", { name: messages.tools.tabs.connection })).toBeVisible();
  });
});

describe("MCP server detail", () => {
  it("gives a reader no delete and no Connection tab (test, refresh, secret and sign-in need tools.update)", () => {
    as(["tools.read"], mcp);
    expect(screen.queryByRole("button", { name: messages.mcp.delete })).toBeNull();
    expect(screen.queryByRole("tab", { name: messages.mcp.tabs.connection })).toBeNull();
  });

  it("gives tools.update the Connection tab and tools.delete the delete button, independently", () => {
    as(["tools.update"], mcp);
    expect(screen.getByRole("tab", { name: messages.mcp.tabs.connection })).toBeVisible();
    expect(screen.queryByRole("button", { name: messages.mcp.delete })).toBeNull();
  });
});
