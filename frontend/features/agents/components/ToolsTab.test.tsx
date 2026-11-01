import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { Agent, AppSummary, AgentToolSources } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { fromAgent } from "../draft";
import { ToolsTab } from "./ToolsTab";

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

function renderTab(stored: Agent, options: Options = {}) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ToolsTab
        orgId="o1"
        agent={stored}
        draft={fromAgent(stored)}
        update={() => undefined}
        errors={{}}
        apps={
          options.appsError ? { ok: false, ...options.appsError } : { ok: true, data: options.apps ?? [] }
        }
        toolSources={
          options.sourcesError
            ? { ok: false, ...options.sourcesError }
            : { ok: true, data: options.sources ?? { sourceIds: [], toolCount: 4, maxTools: 40 } }
        }
        save={options.save}
      />
    </NextIntlClientProvider>,
  );
}

describe("ToolsTab", () => {
  it("lists the org's apps with a switch each and the tool budget", () => {
    renderTab(agent, {
      apps: [app("s1", "Sample", 2), app("s2", "CRM", 5)],
      sources: { sourceIds: ["s1"], toolCount: 6, maxTools: 40 },
    });
    expect(screen.getByRole("switch", { name: "Sample" })).toBeChecked();
    expect(screen.getByRole("switch", { name: "CRM" })).not.toBeChecked();
    expect(screen.getByText("6 of 40 tools")).toBeInTheDocument();
  });
  it("previews the count and refuses to save over the cap", async () => {
    renderTab(agent, { apps: [app("s1", "Big", 37)] });
    await userEvent.click(screen.getByRole("switch", { name: "Big" }));
    expect(screen.getByText("41 of 40 tools: turn an app off to save.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save tools" })).toBeDisabled();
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
    await userEvent.click(screen.getByRole("button", { name: "Save tools" }));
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
