import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import type { Agent } from "@/lib/core/types";
import { ADMIN_ACCESS } from "@/lib/permissions/access";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { AgentSettings } from "./AgentSettings";
import { initialAgentTab, visibleAgentTabs } from "./tab-access";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
  usePathname: () => "/agents/a1",
}));

const agent = {
  id: "a1",
  name: "Support",
  description: "",
  instructions: "",
  kbId: "kb1",
  kbName: "KB",
  modelOverrides: {},
} as unknown as Agent;
const loaded = <T,>(data: T) => ({ ok: true as const, data });
const member = (permissions: string[]) => ({ isPlatformAdmin: false, permissions });

function show(wrapper: (children: React.ReactNode) => React.ReactNode) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {wrapper(
        <AgentSettings
          orgId="o1"
          agent={agent}
          knowledgeBases={loaded([])}
          models={loaded([])}
          roles={loaded([])}
          toolSources={loaded({ sourceIds: [], toolCount: 0, maxTools: 0 })}
          widget={loaded(null)}
          initialTab="overview"
        />,
      )}
    </NextIntlClientProvider>,
  );
}

describe("agent tabs per role", () => {
  it("shows the admin every tab, including Models", () => {
    expect(visibleAgentTabs(ADMIN_ACCESS)).toEqual([
      "overview",
      "instructions",
      "knowledge",
      "tools",
      "models",
      "widget",
      "mcp",
    ]);
  });

  it("never shows Models to a member, even org_admin (D11)", () => {
    expect(visibleAgentTabs(member(presetSet("org_admin")))).not.toContain("models");
  });

  it("shows chat_only the agent itself only", () => {
    expect(visibleAgentTabs(member(presetSet("chat_only")))).toEqual(["overview", "instructions"]);
  });

  it("falls back to Overview for a tab in the URL the member may not see", () => {
    expect(initialAgentTab(member(presetSet("chat_only")), "models")).toBe("overview");
    expect(initialAgentTab(member(presetSet("content_editor")), "widget")).toBe("widget");
  });
});

describe("AgentSettings controls", () => {
  it("gives a chat_only member no Save bar, no delete and no Models tab", () => {
    show((c) => <AsMember codes={presetSet("chat_only")}>{c}</AsMember>);
    expect(screen.queryByRole("tab", { name: messages.agents.tabModels })).toBeNull();
    expect(screen.queryByRole("button", { name: messages.agents.delete })).toBeNull();
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
    // The profile is shown as stored: the field cannot be edited, so no Save bar can ever appear.
    expect(screen.getByRole("textbox", { name: /^Name/ })).toBeDisabled();
  });

  it("shows the delete section only with agents.delete", () => {
    show((c) => <AsMember codes={presetSet("org_admin")}>{c}</AsMember>);
    expect(screen.getByRole("button", { name: messages.agents.delete })).toBeVisible();
  });

  it("keeps the delete button and the Models tab for the platform admin, and edits raise the Save bar", async () => {
    show((c) => <AsAdmin>{c}</AsAdmin>);
    expect(screen.getByRole("tab", { name: messages.agents.tabModels })).toBeVisible();
    expect(screen.getByRole("button", { name: messages.agents.delete })).toBeVisible();
    await userEvent.type(screen.getByRole("textbox", { name: /^Name/ }), "x");
    expect(await screen.findByRole("button", { name: /save/i })).toBeInTheDocument();
  });
});
