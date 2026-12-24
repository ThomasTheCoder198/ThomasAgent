import { render, screen, waitFor } from "@testing-library/react";
import { useState, type ReactNode } from "react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { getSourceOptions, previewSourceOptions, type SourceOption } from "../source-options";
import { toolsTabHref } from "@/features/tools/contract";
import type { AgentSource } from "../tool-source";
import { ApiError } from "@/lib/api/client";
import type { Agent, AppSummary, AppTool, AgentToolSources } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { SaveBar } from "@/components/ui/SaveBar";

import { combineSaveParts, type SavePart } from "../combine-save";
import { fromAgent } from "../draft";
import { ToolsTab } from "./ToolsTab";
import { appPage, mcpPage } from "@/features/tools/contract";
import type { MCPServer as MCPServerRecord } from "@/features/tools/mcp/types";
import { AGENT_SOURCES_PAGE_SIZE } from "../contract";
import type { ComposioSettings as ComposioRecord } from "@/features/tools/composio/types";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));
vi.mock("../source-options", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../source-options")>()),
  getSourceOptions: vi.fn(),
  previewSourceOptions: vi.fn(),
}));
type ToolState = Pick<AppTool, "id" | "policy"> & Partial<Pick<AppTool, "needsReview" | "missing">>;
type MCPServer = MCPServerRecord & { tools?: ToolState[] };
type ComposioSettings = ComposioRecord & { tools?: ToolState[] };

/* The mocked source-options route answers like core: the eligible and review counts come from the tool states. */
const eligibleCount = (tools: ToolState[]) =>
  tools.filter((tool) => tool.policy !== "off" && !tool.needsReview && !tool.missing).length;
const reviewCount = (tools: ToolState[]) => tools.filter((tool) => tool.needsReview && !tool.missing).length;
const appSources = (apps: AppSummary[]): AgentSource[] =>
  apps.map((app) => ({
    sourceId: app.sourceId,
    name: app.name,
    slug: app.slug,
    toolCount: app.toolCount,
    line: "app",
    href: appPage(app.id),
    inactive: !app.activeVersion,
  }));
const mcpSources = (servers: MCPServer[]): AgentSource[] =>
  servers.map((server) => ({
    sourceId: server.sourceId,
    name: server.name,
    slug: server.slug,
    toolCount: server.toolCount,
    line: "mcp",
    href: mcpPage(server.id),
    status: server.status,
    disabled: server.status === "unreachable" || server.status === "auth_required",
    reviewCount: reviewCount(server.tools ?? []),
  }));
const composioSources = (composio: ComposioSettings): AgentSource[] =>
  composio.sourceId
    ? [
        {
          sourceId: composio.sourceId,
          name: "Composio",
          line: "cmp",
          href: toolsTabHref("composio"),
          disabled: composio.status !== "ok",
          status: composio.status,
          toolCount: eligibleCount(composio.tools ?? []),
          reviewCount: reviewCount(composio.tools ?? []),
        },
      ]
    : [];
const needsAttention = (source: AgentSource) =>
  Boolean(
    source.disabled ||
    (source.status && source.status !== "ok") ||
    (source.reviewCount ?? 0) > 0 ||
    source.inactive,
  );
const app = (sourceId: string, name: string, toolCount: number): AppSummary => ({
  id: sourceId,
  sourceId,
  name,
  toolCount,
  slug: name.toLowerCase(),
  activeVersionId: "v1",
  activeVersion: "1.0.0",
  createdAt: "",
  updatedAt: "",
});
type Options = {
  composio?: ComposioSettings;
  composioError?: { message: string; requestId: string };
  mcpServers?: MCPServer[];
  mcpError?: { message: string; requestId: string };
  apps?: AppSummary[];
  sources?: AgentToolSources;
  appsError?: { message: string; requestId: string };
  sourcesError?: { message: string; requestId: string };
  save?: (sourceIds: string[]) => Promise<AgentToolSources>;
};

const agent: Agent = {
  id: "a1",
  name: "A",
  description: "",
  instructions: "",
  kbId: "kb",
  kbName: "KB",
  kbMissing: false,
  modelOverrides: {},
  createdAt: "",
  updatedAt: "",
};

/** Stands in for AgentSettings: the tab reports its part and the page owns the one Save bar. */
function Host({ children }: { children: (onSavePart: (part: SavePart | null) => void) => ReactNode }) {
  const [part, setPart] = useState<SavePart | null>(null);
  const combined = combineSaveParts(part ? [part] : []);
  return (
    <>
      {children(setPart)}
      <SaveBar
        dirty={combined.dirty}
        canSave={combined.canSave}
        saving={combined.saving}
        onSave={() => void combined.save()}
        onDiscard={combined.discard}
      />
    </>
  );
}

async function renderTab(stored: Agent, options: Options = {}) {
  const initial = options.sources ?? { sourceIds: [], toolCount: 4, maxTools: 40 };
  const all = [
    ...appSources(options.apps ?? []),
    ...mcpSources(options.mcpServers ?? []),
    ...(options.composio ? composioSources(options.composio) : []),
  ];
  vi.mocked(getSourceOptions).mockImplementation(async (_org, _agent, line, q, scope, cursor) => {
    const error =
      line === "app" ? options.appsError : line === "mcp" ? options.mcpError : options.composioError;
    if (error) throw new ApiError("INTERNAL_ERROR", error.message, 500, undefined, error.requestId);
    const matched = all
      .filter(
        (row) =>
          row.line === line &&
          (!q || `${row.name} ${row.slug}`.toLocaleLowerCase().includes(q.toLocaleLowerCase())),
      )
      .sort((a, b) => a.name.localeCompare(b.name));
    const counts = {
      all: matched.length,
      enabled: matched.filter((row) => initial.sourceIds.includes(row.sourceId)).length,
      attention: matched.filter(needsAttention).length,
    };
    const scoped = matched.filter(
      (row) =>
        scope === "all" || (scope === "on" ? initial.sourceIds.includes(row.sourceId) : needsAttention(row)),
    );
    const start = Number(cursor ?? 0);
    const data: SourceOption[] = scoped.slice(start, start + AGENT_SOURCES_PAGE_SIZE).map((row) => ({
      id: row.sourceId,
      sourceId: row.sourceId,
      kind: row.line === "cmp" ? "composio" : row.line,
      name: row.name,
      slug: row.slug ?? "",
      toolCount: row.toolCount,
      enabled: initial.sourceIds.includes(row.sourceId),
      reviewCount: row.reviewCount ?? 0,
      hasActiveVersion: !row.inactive,
      status: row.status,
    }));
    return {
      data,
      counts,
      page: {
        cursor:
          start + AGENT_SOURCES_PAGE_SIZE < scoped.length ? String(start + AGENT_SOURCES_PAGE_SIZE) : null,
        limit: AGENT_SOURCES_PAGE_SIZE,
      },
    };
  });
  vi.mocked(previewSourceOptions).mockImplementation(async (_org, _agent, ids) => ({
    toolCount:
      initial.toolCount +
      all.reduce(
        (delta, row) =>
          delta +
          (Number(ids.includes(row.sourceId)) - Number(initial.sourceIds.includes(row.sourceId))) *
            row.toolCount,
        0,
      ),
    maxTools: initial.maxTools,
  }));
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Host>
        {(onSavePart) => (
          <ToolsTab
            onSavePart={onSavePart}
            orgId="o1"
            agent={stored}
            draft={fromAgent(stored)}
            update={() => undefined}
            errors={{}}
            toolSources={
              options.sourcesError
                ? { ok: false, ...options.sourcesError }
                : { ok: true, data: options.sources ?? { sourceIds: [], toolCount: 4, maxTools: 40 } }
            }
            save={options.save}
          />
        )}
      </Host>
    </NextIntlClientProvider>,
  );
  await waitFor(() => expect(document.querySelector('[aria-busy="true"]')).toBeNull());
}

const mcp = (n: number, status: MCPServer["status"] = "ok", extra: Partial<MCPServer> = {}): MCPServer => ({
  id: `m${n}`,
  sourceId: `m${n}`,
  slug: `srv${String(n).padStart(3, "0")}`,
  name: `Server ${String(n).padStart(3, "0")}`,
  status,
  url: "https://example.com/mcp",
  transport: "streamable_http",
  authKind: "none",
  hasSecret: false,
  lastErrorCode: "",
  lastCheckedAt: null,
  toolCount: 1,
  createdAt: "",
  updatedAt: "",
  ...extra,
});
const many = (count: number) => Array.from({ length: count }, (_, i) => mcp(i + 1));

describe("ToolsTab", () => {
  it("keeps KB tools visible and offers Retry when Composio cannot load", async () => {
    await renderTab(agent, { composioError: { message: "down", requestId: "req_cmp" } });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
    expect(screen.getByText("Could not load Composio.")).toBeVisible();
    expect(screen.getByText(/req_cmp/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });
  it("offers one Composio source with eligible count and the shared budget", async () => {
    await renderTab(agent, {
      composio: {
        configured: true,
        hasKey: true,
        sourceId: "cmp1",
        status: "ok",
        toolkits: ["github"],
        lastErrorCode: "",
        maxToolkits: 50,
        tools: [
          { id: "c1", policy: "auto" },
          { id: "c2", policy: "ask" },
          { id: "c3", policy: "off" },
          { id: "c4", policy: "auto", needsReview: true },
          { id: "c5", policy: "auto", missing: true },
        ] as ToolState[],
      },
    });
    expect(screen.getByRole("heading", { name: "Composio" })).toBeVisible();
    expect(screen.getAllByRole("switch", { name: "Composio" })).toHaveLength(1);
    expect(screen.getByText("2 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("switch", { name: "Composio" }));
    expect(await screen.findByText("This Agent uses 6 of 40 tools")).toBeVisible();
  });
  it("names each Manage link by its source: the visible word first, then which source", async () => {
    await renderTab(agent, { apps: [app("s1", "Notes", 2), app("s2", "Mail", 3)] });
    expect(screen.getByRole("link", { name: "Manage: Notes" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Manage: Mail" })).toBeVisible();
  });
  it.each(["unknown", "unavailable", "rejected"] as const)(
    "disables Composio when %s and retains selection",
    async (status) => {
      await renderTab(agent, {
        composio: {
          configured: true,
          hasKey: true,
          sourceId: "cmp1",
          status,
          toolkits: ["github"],
          lastErrorCode: "",
          maxToolkits: 50,
        },
        sources: { sourceIds: ["cmp1"], toolCount: 4, maxTools: 40 },
      });
      expect(screen.getByRole("switch", { name: "Composio" })).toBeDisabled();
      expect(screen.getByRole("switch", { name: "Composio" })).toBeChecked();
      expect(screen.getByRole("link", { name: "Manage: Composio" })).toHaveAttribute(
        "href",
        "/tools?tab=composio",
      );
    },
  );
  it("offers both source types in an empty catalog", async () => {
    await renderTab(agent);
    expect(screen.getByRole("link", { name: "Connect an MCP server" })).toHaveAttribute(
      "href",
      "/tools?tab=mcp",
    );
  });
  it("keeps Apps editable when only MCP servers fail, with Retry and the request ID in that group", async () => {
    await renderTab(agent, {
      apps: [app("s1", "Sample", 2)],
      mcpError: { message: "down", requestId: "req_mcp" },
    });
    expect(screen.getByRole("switch", { name: "Sample" })).toBeEnabled();
    expect(screen.getByText("Could not load MCP client.")).toBeVisible();
    expect(screen.getByText(/req_mcp/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });
  it("groups MCP sources, previews their counts, and preserves disabled selections on save", async () => {
    const server = (sourceId: string, status: MCPServer["status"]): MCPServer => ({
      id: sourceId,
      sourceId,
      slug: sourceId,
      name: sourceId,
      status,
      url: "https://example.com/mcp",
      transport: "streamable_http",
      authKind: "none",
      hasSecret: false,
      lastErrorCode: "",
      lastCheckedAt: null,
      toolCount: 2,
      createdAt: "",
      updatedAt: "",
    });
    const save = vi.fn().mockResolvedValue({ sourceIds: ["down", "ready"], toolCount: 8, maxTools: 40 });
    await renderTab(agent, {
      apps: [app("s1", "Sample", 1)],
      mcpServers: [server("ready", "ok"), server("down", "unreachable"), server("auth", "auth_required")],
      sources: { sourceIds: ["down"], toolCount: 6, maxTools: 40 },
      save,
    });
    expect(screen.getByRole("heading", { name: "MCP client" })).toBeVisible();
    expect(screen.getByRole("switch", { name: "down" })).toBeDisabled();
    expect(screen.getByRole("switch", { name: "down" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "auth" })).toBeDisabled();
    expect(screen.getByText("Unreachable")).toBeVisible();
    expect(screen.getByText("Authentication required")).toBeVisible();
    expect(screen.getByRole("link", { name: "Manage: ready" })).toHaveAttribute("href", "/tools/mcp/ready");
    await userEvent.click(screen.getByRole("switch", { name: "ready" }));
    expect(await screen.findByText("This Agent uses 8 of 40 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(save).toHaveBeenCalledWith(["down", "ready"]);
  });
  it("lists the org's apps with a switch each and the tool budget", async () => {
    await renderTab(agent, {
      apps: [app("s1", "Sample", 2), app("s2", "CRM", 5)],
      sources: { sourceIds: ["s1"], toolCount: 6, maxTools: 40 },
    });
    expect(screen.getByRole("switch", { name: "Sample" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "CRM" })).not.toBeChecked();
    expect(await screen.findByText("This Agent uses 6 of 40 tools")).toBeInTheDocument();
  });
  it("shows each source's tool count, and a warning meter near the cap", async () => {
    await renderTab(agent, { apps: [app("s1", "Big", 30)] });
    expect(screen.getByText("30 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("switch", { name: "Big" }));
    expect(await screen.findByRole("meter", { name: "This Agent uses 34 of 40 tools" })).toBeVisible();
    expect(screen.getByText("Close to the limit of 40 tools per Agent.")).toBeVisible();
  });
  it("previews the count and refuses to save over the cap", async () => {
    await renderTab(agent, { apps: [app("s1", "Big", 37)] });
    await userEvent.click(screen.getByRole("switch", { name: "Big" }));
    expect(
      await screen.findByText("1 tool over the limit of 40: turn a source off to save."),
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("button", { name: "Save changes" })).toBeDisabled());
  });
  it("shows the server's TOO_MANY_TOOLS field error and keeps the selection", async () => {
    const save = vi
      .fn()
      .mockRejectedValue(
        new ApiError(
          "VALIDATION_FAILED",
          "x",
          400,
          { fields: [{ field: "sourceIds", code: "TOO_MANY_TOOLS" }] },
          "req_12345678",
        ),
      );
    await renderTab(agent, { apps: [app("s1", "Sample", 2)], save });
    await userEvent.click(screen.getByRole("switch", { name: "Sample" }));
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(await screen.findByText("Too many tools for one Agent (limit 40).")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Sample" })).toBeChecked();
  });
  it("shows an empty state that links to the Tools page", async () => {
    await renderTab(agent);
    expect(screen.getByRole("link", { name: "Add a Custom App" })).toHaveAttribute("href", "/tools?tab=apps");
  });
  it("keeps the KB list and shows a load error for apps separately", async () => {
    await renderTab(agent, { appsError: { message: "down", requestId: "req_12345678" } });
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
    expect(screen.getByText(/req_12345678/)).toBeInTheDocument();
  });
  it("disables app editing when sources fail and offers retry", async () => {
    await renderTab(agent, {
      apps: [app("s1", "Sample", 2)],
      sourcesError: { message: "down", requestId: "req_sources" },
    });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getByText(/req_sources/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });
  it("lists the four KB tools while the KB exists", async () => {
    await renderTab(agent);
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
  });

  it("lists no tool for an Agent whose KB is gone, and says why (R8)", async () => {
    await renderTab({ ...agent, kbMissing: true });
    expect(screen.queryAllByRole("listitem")).toHaveLength(0);
    expect(screen.getByText("These tools return once you pick a Knowledge Base.")).toBeInTheDocument();
  });

  it("shows no search or scope for a few sources", async () => {
    await renderTab(agent, { mcpServers: many(3) });
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
    expect(screen.getByText("0 of 3 on")).toBeVisible();
  });
  it("pages a large MCP group and keeps a toggle across pages", async () => {
    await renderTab(agent, { mcpServers: many(57) });
    expect(screen.getAllByRole("switch")).toHaveLength(AGENT_SOURCES_PAGE_SIZE);
    expect(screen.getByText("Page 1 of 6")).toBeVisible();
    await userEvent.click(screen.getByRole("switch", { name: "Server 001" }));
    await userEvent.click(screen.getByRole("button", { name: "Next page" }));
    expect(await screen.findByRole("switch", { name: "Server 011" })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Previous page" }));
    await waitFor(() => expect(screen.getByRole("switch", { name: "Server 001" })).toBeChecked());
    expect(screen.getByText("Unsaved")).toBeVisible();
    expect(screen.getByText("0 of 57 on")).toBeVisible();
  });
  it("searches name and slug and says when nothing matches", async () => {
    await renderTab(agent, { mcpServers: many(57) });
    await userEvent.type(screen.getByRole("searchbox", { name: "Search tool sources" }), "srv042");
    await waitFor(() => expect(screen.getAllByRole("switch")).toHaveLength(1));
    expect(screen.getByRole("switch", { name: "Server 042" })).toBeVisible();
    await userEvent.clear(screen.getByRole("searchbox", { name: "Search tool sources" }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search tool sources" }), "nope");
    expect(await screen.findByText("No source matches this search.")).toBeVisible();
  });
  it("scopes to sources that are on, keeping one just switched off until saved", async () => {
    await renderTab(agent, {
      mcpServers: many(30),
      sources: { sourceIds: ["m7"], toolCount: 5, maxTools: 40 },
    });
    await userEvent.click(screen.getByRole("radio", { name: "On · 1" }));
    await waitFor(() => expect(screen.getAllByRole("switch")).toHaveLength(1));
    await userEvent.click(screen.getByRole("switch", { name: "Server 007" }));
    expect(screen.getByRole("switch", { name: "Server 007" })).not.toBeChecked();
    expect(screen.getByText("Unsaved")).toBeVisible();
  });
  it("gathers the servers that need a look: unhealthy, unchecked or waiting for review", async () => {
    const review = mcp(2, "ok", {
      tools: [
        { id: "t1", policy: "auto", needsReview: true },
        { id: "t2", policy: "auto", needsReview: true },
      ] as ToolState[],
    });
    await renderTab(agent, {
      mcpServers: [...many(12).slice(2), mcp(1, "auth_required"), review, mcp(99, "unknown")],
    });
    await userEvent.click(screen.getByRole("radio", { name: "Needs attention · 3" }));
    await waitFor(() => expect(screen.getAllByRole("switch")).toHaveLength(3));
    expect(screen.getByText("2 tools need review")).toBeVisible();
    expect(screen.getByText("Authentication required")).toBeVisible();
    expect(screen.getByText("Not checked")).toBeVisible();
  });

  it("keeps a newly enabled draft visible in On across server pages and search", async () => {
    const save = vi.fn().mockResolvedValue({ sourceIds: ["m11"], toolCount: 5, maxTools: 40 });
    await renderTab(agent, { mcpServers: many(30), save });
    await userEvent.click(screen.getByRole("button", { name: "Next page" }));
    await userEvent.click(await screen.findByRole("switch", { name: "Server 011" }));
    await userEvent.click(screen.getByRole("radio", { name: "On · 0" }));
    await waitFor(() => expect(screen.getByRole("switch", { name: "Server 011" })).toBeEnabled());
    expect(screen.getByRole("switch", { name: "Server 011" })).toBeChecked();
    expect(screen.getByText("Unsaved")).toBeVisible();
    await userEvent.type(screen.getByRole("searchbox"), "srv011");
    await waitFor(() => expect(screen.getByRole("switch", { name: "Server 011" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(save).toHaveBeenCalledWith(["m11"]);
  });

  it("orders sources by name with the app's collation, Vietnamese names included", async () => {
    await renderTab(agent, {
      apps: [app("s1", "Zalo", 1), app("s2", "Đơn hàng", 1), app("s3", "Bán hàng", 1)],
    });
    expect(screen.getAllByRole("switch").map((item) => item.getAttribute("aria-label"))).toEqual([
      "Bán hàng",
      "Đơn hàng",
      "Zalo",
    ]);
  });
});
