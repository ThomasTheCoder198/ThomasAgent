import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { Composer } from "./Composer";

const composer = (
  <Composer
    busy={false}
    onSend={vi.fn()}
    onStop={vi.fn()}
    onSteer={vi.fn()}
    canSteer={false}
    models={[]}
    providerNames={{}}
    hasModels
    modelId="m1"
    onModelChange={vi.fn()}
    scope={null}
    contextRatio={0}
    modelLabel="Mimo Pro"
  />
);
const intl = (children: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={messages}>
    {children}
  </NextIntlClientProvider>
);

describe("composer model picker", () => {
  it("is not rendered for a member: only the admin chooses models (D11)", () => {
    render(intl(<AsMember codes={presetSet("org_admin")}>{composer}</AsMember>));
    expect(screen.queryByRole("combobox", { name: messages.chat.model })).toBeNull();
    expect(screen.getByRole("textbox", { name: messages.chat.inputLabel })).toBeVisible();
  });

  it("shows the Agent's default model as a plain label for a member, with no picker", () => {
    render(intl(<AsMember codes={presetSet("chat_only")}>{composer}</AsMember>));
    expect(screen.getByText("Default model: Mimo Pro")).toBeVisible();
    expect(screen.queryByRole("combobox")).toBeNull();
  });

  it("shows the picker and no label for the platform admin", () => {
    render(intl(<AsAdmin>{composer}</AsAdmin>));
    expect(screen.queryByText("Default model: Mimo Pro")).toBeNull();
  });

  it("is rendered for the platform admin", () => {
    render(intl(<AsAdmin>{composer}</AsAdmin>));
    expect(screen.getByRole("combobox", { name: messages.chat.model })).toBeVisible();
  });
});
