import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import type { Organization } from "./contract";
import { OrgPlate } from "./OrgPlate";

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }),
  usePathname: () => "/chat",
}));
vi.mock("./actions", () => ({ switchOrg: vi.fn() }));
vi.mock("./api", () => ({
  listOrganizationsPage: () => vi.fn(),
  createOrganization: vi.fn(),
  retryOrganization: vi.fn(),
  updateOrganization: vi.fn(),
}));

const demo: Organization = {
  id: "o1",
  name: "Công ty Demo",
  deletedAt: null,
  purgeAfter: null,
  purgeStartedAt: null,
  deleteRetentionSeconds: 604800,
  externalParsing: true,
  ragxStatus: "ready",
  ragxErrorCode: null,
  settingsSynced: true,
  defaultKnowledgeBaseId: null,
  createdAt: "2026-10-10T00:00:00Z",
  updatedAt: "2026-10-10T00:00:00Z",
};

async function openMenu(wrapper: (children: React.ReactNode) => React.ReactNode) {
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {wrapper(<OrgPlate orgs={[demo]} current={demo} />)}
    </NextIntlClientProvider>,
  );
  await userEvent.click(screen.getByRole("button", { name: /Công ty Demo/ }));
}

describe("OrgPlate by role", () => {
  it("gives a member the switcher only: no create, settings or deleted-orgs entry", async () => {
    await openMenu((c) => <AsMember codes={["chat.use"]}>{c}</AsMember>);
    expect(await screen.findByRole("menuitem", { name: /Công ty Demo/ })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: messages.orgs.new })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: messages.orgs.settings })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: messages.orgs.deletedTitle })).toBeNull();
  });

  it("keeps create, settings and deleted orgs for the platform admin", async () => {
    await openMenu((c) => <AsAdmin>{c}</AsAdmin>);
    expect(await screen.findByRole("menuitem", { name: messages.orgs.new })).toBeVisible();
    expect(screen.getByRole("menuitem", { name: messages.orgs.settings })).toBeVisible();
    expect(screen.getByRole("menuitem", { name: messages.orgs.deletedTitle })).toBeVisible();
  });
});
