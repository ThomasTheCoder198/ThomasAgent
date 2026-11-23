import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import type { Model } from "@/features/registry/types";
import type { Agent, OrgModelRole } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { fromAgent, type AgentDraft } from "../draft";
import { ModelsTab } from "./ModelsTab";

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
const model = {
  id: "m1",
  providerId: "p1",
  displayName: "Fake chat",
  modelRef: "fake",
  capabilities: ["chat"],
} as unknown as Model;

function renderTab(source: OrgModelRole["source"]) {
  const roles = [{ role: "chat.default", modelId: null, effectiveModelId: "m1", source }] as OrgModelRole[];
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <ModelsTab
        orgId="o1"
        agent={agent}
        draft={fromAgent(agent)}
        update={() => undefined}
        errors={{}}
        models={{ ok: true, data: [model] }}
        roles={{ ok: true, data: roles }}
      />
    </NextIntlClientProvider>,
  );
}

describe("ModelsTab inherited model", () => {
  it("names the org when the org's own role supplies the model", () => {
    renderTab("org");
    expect(screen.getByText("Org default · Fake chat")).toBeVisible();
  });

  it("names the platform when the platform role supplies it", () => {
    renderTab("platform");
    expect(screen.getByText("Platform default · Fake chat")).toBeVisible();
  });

  it("offers the Settings model combobox only for an own model", async () => {
    renderTab("platform");
    expect(screen.queryByRole("combobox")).toBeNull();
    await userEvent.click(screen.getAllByRole("radio", { name: "Own model" })[0]!);
    expect(screen.getAllByRole("combobox")[0]).toHaveTextContent("Choose a model");
  });
});

/** Keeps the draft in state like the editor does, so a click shows its effect. */
function StatefulTab({ onUpdate }: { onUpdate: (patch: Partial<AgentDraft>) => void }) {
  const [draft, setDraft] = useState(fromAgent(agent));
  return (
    <ModelsTab
      orgId="o1"
      agent={agent}
      draft={draft}
      update={(patch) => {
        onUpdate(patch);
        setDraft((d) => ({ ...d, ...patch }));
      }}
      errors={{}}
      models={{ ok: true, data: [model] }}
      roles={{ ok: true, data: [] }}
    />
  );
}

describe("ModelsTab image attachment policy", () => {
  function renderPolicy() {
    const onUpdate = vi.fn();
    render(
      <NextIntlClientProvider locale="en" messages={messages}>
        <StatefulTab onUpdate={onUpdate} />
      </NextIntlClientProvider>,
    );
    return onUpdate;
  }

  it("offers exactly the three policies and starts on Automatic", () => {
    renderPolicy();
    const group = screen.getByRole("radiogroup", { name: "Image attachments" });
    const radios = within(group).getAllByRole("radio");
    expect(radios.map((r) => r.textContent)).toEqual([
      "Automatic",
      "Native when supported",
      "Always describe",
    ]);
    expect(within(group).getByRole("radio", { name: "Automatic" })).toBeChecked();
  });

  it("explains the chosen policy and updates the draft when another is picked", async () => {
    const onUpdate = renderPolicy();
    expect(screen.getByText(/goes straight to a chat model that can see/)).toBeVisible();
    await userEvent.click(screen.getByRole("radio", { name: "Always describe" }));
    expect(onUpdate).toHaveBeenCalledWith({ attachmentPolicy: "always_extract" });
    expect(screen.getByText(/never sees the image/)).toBeVisible();
    expect(screen.queryByText(/goes straight to a chat model that can see/)).toBeNull();
  });
});
