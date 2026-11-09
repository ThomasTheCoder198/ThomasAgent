import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";

import type { Model } from "@/features/registry/types";
import type { Agent, OrgModelRole } from "@/lib/core/types";
import messages from "@/messages/en.json";

import { fromAgent } from "../draft";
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
