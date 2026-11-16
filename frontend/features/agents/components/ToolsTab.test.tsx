import { render, screen } from "@testing-library/react";
import { useState, type ReactNode } from "react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { Agent, AppSummary, AgentToolSources } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { SaveBar } from "@/components/ui/SaveBar";

import { combineSaveParts, type SavePart } from "../combine-save";
import { fromAgent } from "../draft";
import { ToolsTab } from "./ToolsTab";
import type { MCPServer } from "@/features/tools/mcp/types";
import type { ComposioSettings } from "@/features/tools/composio/types";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));
vi.mock("@/lib/useNotify", () => ({ useNotify: () => ({ success: vi.fn(), error: vi.fn() }) }));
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

function renderTab(stored: Agent, options: Options = {}) {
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
            apps={
              options.appsError ? { ok: false, ...options.appsError } : { ok: true, data: options.apps ?? [] }
            }
            mcpServers={
              options.mcpError
                ? { ok: false, ...options.mcpError }
                : { ok: true, data: options.mcpServers ?? [] }
            }
            composio={
              options.composioError
                ? { ok: false, ...options.composioError }
                : {
                    ok: true,
                    data: options.composio ?? {
                      configured: false,
                      hasKey: false,
                      toolkits: [],
                      status: "unknown",
                      lastErrorCode: "",
                      maxToolkits: 50,
                    },
                  }
            }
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
}

describe("ToolsTab", () => {
  it("keeps KB tools visible and offers Retry when Composio cannot load", () => {
    renderTab(agent, { composioError: { message: "down", requestId: "req_cmp" } });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
    expect(screen.getByText("Could not load Composio.")).toBeVisible();
    expect(screen.getByText(/req_cmp/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });
  it("offers one Composio source with eligible count and the shared budget", async () => {
    renderTab(agent, {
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
        ] as ComposioSettings["tools"],
      },
    });
    expect(screen.getByRole("heading", { name: "Composio" })).toBeVisible();
    expect(screen.getAllByRole("switch", { name: "Composio" })).toHaveLength(1);
    expect(screen.getByText("Off · has 2 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("switch", { name: "Composio" }));
    expect(screen.getByText("This Agent uses 6 of 40 tools")).toBeVisible();
  });
  it("names each Manage link by its source: the visible word first, then which source", () => {
    renderTab(agent, { apps: [app("s1", "Notes", 2), app("s2", "Mail", 3)] });
    expect(screen.getByRole("link", { name: "Manage: Notes" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Manage: Mail" })).toBeVisible();
  });
  it.each(["unknown", "unavailable", "rejected"] as const)(
    "disables Composio when %s and retains selection",
    (status) => {
      renderTab(agent, {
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
      expect(screen.getByRole("link", { name: "Manage: Composio" })).toHaveAttribute("href", "/tools");
    },
  );
  it("offers both source types in an empty catalog", () => {
    renderTab(agent);
    expect(screen.getByRole("link", { name: "Connect an MCP server" })).toHaveAttribute("href", "/tools");
  });
  it("keeps KB tools visible but prevents editing an incompletely loaded source catalog", () => {
    renderTab(agent, { apps: [app("s1", "Sample", 2)], mcpError: { message: "down", requestId: "req_mcp" } });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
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
    renderTab(agent, {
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
    expect(screen.getByText("This Agent uses 8 of 40 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(save).toHaveBeenCalledWith(["down", "ready"]);
  });
  it("lists the org's apps with a switch each and the tool budget", () => {
    renderTab(agent, {
      apps: [app("s1", "Sample", 2), app("s2", "CRM", 5)],
      sources: { sourceIds: ["s1"], toolCount: 6, maxTools: 40 },
    });
    expect(screen.getByRole("switch", { name: "Sample" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "CRM" })).not.toBeChecked();
    expect(screen.getByText("This Agent uses 6 of 40 tools")).toBeInTheDocument();
  });
  it("shows a per-source line that says what the switch does, and a warning meter near the cap", async () => {
    renderTab(agent, { apps: [app("s1", "Big", 30)] });
    expect(screen.getByText("Off · has 30 tools")).toBeVisible();
    await userEvent.click(screen.getByRole("switch", { name: "Big" }));
    expect(screen.getByText("On · adds 30 tools")).toBeVisible();
    expect(screen.getByRole("meter", { name: "This Agent uses 34 of 40 tools" })).toBeVisible();
    expect(screen.getByText("Close to the limit of 40 tools per Agent.")).toBeVisible();
  });
  it("previews the count and refuses to save over the cap", async () => {
    renderTab(agent, { apps: [app("s1", "Big", 37)] });
    await userEvent.click(screen.getByRole("switch", { name: "Big" }));
    expect(screen.getByText("1 tool over the limit of 40: turn a source off to save.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save changes" })).toBeDisabled();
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
    renderTab(agent, { apps: [app("s1", "Sample", 2)], save });
    await userEvent.click(screen.getByRole("switch", { name: "Sample" }));
    await userEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(await screen.findByText("Too many tools for one Agent (limit 40).")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Sample" })).toBeChecked();
  });
  it("shows an empty state that links to the Tools page", () => {
    renderTab(agent);
    expect(screen.getByRole("link", { name: "Add a Custom App" })).toHaveAttribute("href", "/tools");
  });
  it("keeps the KB list and shows a load error for apps separately", () => {
    renderTab(agent, { appsError: { message: "down", requestId: "req_12345678" } });
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
    expect(screen.getByText(/req_12345678/)).toBeInTheDocument();
  });
  it("disables app editing when sources fail and offers retry", () => {
    renderTab(agent, {
      apps: [app("s1", "Sample", 2)],
      sourcesError: { message: "down", requestId: "req_sources" },
    });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.getByText(/req_sources/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });
  it("lists the four KB tools while the KB exists", () => {
    renderTab(agent);
    expect(screen.getAllByRole("listitem")).toHaveLength(4);
  });

  it("lists no tool for an Agent whose KB is gone, and says why (R8)", () => {
    renderTab({ ...agent, kbMissing: true });
    expect(screen.queryAllByRole("listitem")).toHaveLength(0);
    expect(screen.getByText("These tools return once you pick a Knowledge Base.")).toBeInTheDocument();
  });
});
