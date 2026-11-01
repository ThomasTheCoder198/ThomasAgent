import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
const { org, apps } = vi.hoisted(() => ({ org: vi.fn(), apps: vi.fn() }));
vi.mock("next-intl/server", () => ({ getTranslations: async () => (key: string) => key }));
vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: org }));
vi.mock("@/features/tools/server", () => ({ listApps: apps }));
vi.mock("@/features/tools/mcp/server", () => ({ listMcpServers: async () => ({ ok: true, data: [] }) }));
vi.mock("@/features/tools/mcp/McpServerList", () => ({ McpServerList: () => <p>MCP servers</p> }));
vi.mock("@/features/tools/mcp/AddMcpServerDialog", () => ({ AddMcpServerDialog: () => null }));
vi.mock("@/features/tools/components/AppList", () => ({
  AppList: ({ apps }: { apps: { id: string }[] }) =>
    apps.length ? (
      apps.map((a) => (
        <a key={a.id} href={`/tools/${a.id}`}>
          {a.id}
        </a>
      ))
    ) : (
      <a href="/app-contract.md">No Apps yet</a>
    ),
}));
vi.mock("@/features/tools/components/UploadAppDialog", () => ({ UploadAppButton: () => null }));
vi.mock("@/features/shell/PageHeader", () => ({ PageHeader: () => null }));
vi.mock("@/features/orgs/NoOrgState", () => ({ NoOrgState: () => <p>No org</p> }));
vi.mock("@/features/knowledge-bases/components/LoadFailure", () => ({
  LoadFailure: ({ requestId }: { requestId?: string }) => <p>Unavailable {requestId}</p>,
  ServiceUnavailable: ({ requestId }: { requestId?: string }) => <p>Unavailable {requestId}</p>,
}));
import Page from "./page";
describe("Tools page", () => {
  it("uses NoOrgState when no org is selected", async () => {
    org.mockResolvedValue({ org: null });
    expect(renderToStaticMarkup(await Page())).toContain("No org");
  });
  it("shows core failures with requestId", async () => {
    org.mockResolvedValue({ org: { id: "o1" } });
    apps.mockResolvedValue({ ok: false, requestId: "req_12345678" });
    expect(renderToStaticMarkup(await Page())).toContain("req_12345678");
  });
  it("shows the empty contract link", async () => {
    org.mockResolvedValue({ org: { id: "o1" } });
    apps.mockResolvedValue({ ok: true, data: [] });
    expect(renderToStaticMarkup(await Page())).toContain("/app-contract.md");
  });
  it("links two apps to detail", async () => {
    org.mockResolvedValue({ org: { id: "o1" } });
    apps.mockResolvedValue({ ok: true, data: [{ id: "a1" }, { id: "a2" }] });
    const html = renderToStaticMarkup(await Page());
    expect(html).toContain("/tools/a1");
    expect(html).toContain("/tools/a2");
  });
});
