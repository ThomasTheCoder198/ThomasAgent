import { renderToStaticMarkup } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { org, composio } = vi.hoisted(() => ({ org: vi.fn(), composio: vi.fn() }));
vi.mock("@/features/tools/composio/server", () => ({ getComposioStatus: composio }));
vi.mock("@/features/tools/composio/ComposioPanel", () => ({ ComposioPanel: () => <p>Composio settings</p> }));
vi.mock("next-intl/server", () => ({ getTranslations: async () => (key: string) => key }));
vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: org }));
vi.mock("@/features/tools/mcp/McpServerList", () => ({ McpServerList: () => <p>MCP servers</p> }));
vi.mock("@/features/tools/mcp/AddMcpServerDialog", () => ({
  AddMcpServerDialog: () => <button>Add MCP</button>,
}));
vi.mock("@/features/tools/components/AppList", () => ({ AppList: () => <p>Apps list</p> }));
vi.mock("@/features/tools/components/SourceTabs", () => ({
  SourceTabs: ({ active, panes }: { active: string; panes: Record<string, unknown> }) => (
    <div data-active={active}>{panes[active] as never}</div>
  ),
}));
vi.mock("@/features/tools/components/UploadAppDialog", () => ({
  UploadAppButton: () => <button>Upload App</button>,
}));
vi.mock("@/features/shell/PageHeader", () => ({
  PageHeader: ({ actions }: { actions?: unknown }) => <header>{actions as never}</header>,
}));
vi.mock("@/features/orgs/NoOrgState", () => ({ NoOrgState: () => <p>No org</p> }));
vi.mock("@/features/knowledge-bases/components/LoadFailure", () => ({
  LoadFailure: ({ requestId }: { requestId?: string }) => <p>Unavailable {requestId}</p>,
  ServiceUnavailable: ({ requestId }: { requestId?: string }) => <p>Unavailable {requestId}</p>,
}));
import Page from "./page";

const render = async (tab?: string) =>
  renderToStaticMarkup(await Page({ searchParams: Promise.resolve({ tab }) }));

describe("Tools page", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    org.mockResolvedValue({ org: { id: "o1" } });
    composio.mockResolvedValue({ ok: true, data: { configured: false } });
  });
  it("opens on Apps by default and does not ask for the other tabs' data", async () => {
    const html = await render();
    expect(html).toContain('data-active="apps"');
    expect(html).toContain("Apps list");
    expect(html).not.toContain("MCP servers");
    expect(composio).not.toHaveBeenCalled();
  });
  it("falls back to Apps for an unknown tab", async () => {
    expect(await render("nope")).toContain('data-active="apps"');
  });
  it("shows the MCP tab for ?tab=mcp", async () => {
    const html = await render("mcp");
    expect(html).toContain('data-active="mcp"');
    expect(html).toContain("MCP servers");
  });
  it("puts each tab's own primary action in the page header, as Apps does", async () => {
    const apps = await render();
    expect(apps).toContain("Upload App");
    expect(apps).not.toContain("Add MCP");
    const mcp = await render("mcp");
    expect(mcp).toContain("Add MCP");
    expect(mcp).not.toContain("Upload App");
    const composioHtml = await render("composio");
    expect(composioHtml).not.toContain("Upload App");
    expect(composioHtml).not.toContain("Add MCP");
  });
  it("loads Composio only on its tab and shows its failure with the requestId", async () => {
    composio.mockResolvedValue({ ok: false, requestId: "req_composio" });
    expect(await render("composio")).toContain("req_composio");
    composio.mockResolvedValue({ ok: true, data: { configured: true } });
    expect(await render("composio")).toContain("Composio settings");
  });
  it("uses NoOrgState when no org is selected", async () => {
    org.mockResolvedValue({ org: null });
    expect(await render()).toContain("No org");
  });
  it("shows a core failure with requestId", async () => {
    org.mockResolvedValue({ failed: true, requestId: "req_12345678" });
    expect(await render()).toContain("req_12345678");
  });
});

vi.mock("@/lib/permissions/server", async () => {
  const { ADMIN_ACCESS } = await import("@/lib/permissions/access");
  return { getAccess: async () => ADMIN_ACCESS, requireCan: async () => ADMIN_ACCESS };
});
