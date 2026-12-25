import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement, ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import JobsPage from "@/app/(workspace)/settings/jobs/page";
import { NoOrg } from "@/features/settings/components/ScopeParts";
import { AsAdmin, AsMember } from "@/lib/permissions/testing";
import messages from "@/messages/en.json";

import { NoOrgState } from "./NoOrgState";

vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn(), refresh: vi.fn() }) }));
vi.mock("next-intl/server", () => ({
  getTranslations: async (namespace: "orgs" | "jobs") => (key: string) =>
    (messages[namespace] as unknown as Record<string, string>)[key],
}));
vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: async () => ({ org: null, failed: false }) }));
vi.mock("@/features/jobs/server", () => ({ loadDeadLetters: vi.fn() }));
vi.mock("@/lib/permissions/server", () => ({ requireCan: vi.fn() }));
vi.mock("@/features/shell/PageHeader", () => ({ PageHeader: () => null }));

/** There is no `/orgs` page: without an org, each of these opens the switcher's own create dialog instead. */
const places: [string, () => Promise<ReactElement>, string][] = [
  ["a business page", () => NoOrgState(), messages.orgs.new],
  ["the Jobs page", () => JobsPage(), messages.orgs.new],
  ["the Settings org tab", async () => <NoOrg failed={false} />, messages.settings.noOrgAction],
];

const inApp = (role: (children: ReactNode) => ReactNode, children: ReactNode) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      {role(children)}
    </NextIntlClientProvider>,
  );

describe.each(places)("without an org, %s", (_, page, action) => {
  it("lets the platform admin create one in place", async () => {
    inApp((c) => <AsAdmin>{c}</AsAdmin>, await page());
    expect(screen.queryByRole("link")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: action }));
    expect(await screen.findByRole("dialog", { name: messages.orgs.createTitle })).toBeVisible();
  });

  it("offers a member no action, since only the admin creates orgs", async () => {
    inApp((c) => <AsMember codes={[]}>{c}</AsMember>, await page());
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
