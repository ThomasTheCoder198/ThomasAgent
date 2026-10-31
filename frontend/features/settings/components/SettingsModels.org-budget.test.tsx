import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { BudgetStatus, OrgBudgetStatus } from "@/lib/core/types";
import en from "@/messages/en.json";

import { SettingsModels } from "./SettingsModels";

const refresh = vi.fn();
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));
const updateOrgBudget = vi.fn();
vi.mock("@/features/budget/api", () => ({
  updateBudget: vi.fn(),
  updateOrgBudget: (...a: unknown[]) => updateOrgBudget(...a),
  raiseToday: vi.fn(),
  raiseOrgToday: vi.fn(),
}));
vi.mock("../api", () => ({ saveRoles: vi.fn(), syncProvider: vi.fn() }));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ORG = { id: "org-1", name: "Org One" };
const platform: BudgetStatus = {
  dailyUsd: 5,
  runUsd: 0.5,
  todayOverrideUsd: null,
  effectiveDailyUsd: 5,
  spentTodayUsd: 1,
  unpricedCallsToday: 0,
  resetsAt: "2026-10-25T00:00:00Z",
};
const orgCapped: OrgBudgetStatus = {
  dailyUsd: 2,
  runUsd: null,
  todayOverrideUsd: null,
  effectiveDailyUsd: 2,
  spentTodayUsd: 0.5,
  unpricedCallsToday: 0,
  resetsAt: "2026-10-25T00:00:00Z",
};

const renderPage = () =>
  render(
    <NextIntlClientProvider locale="en" messages={en}>
      <SettingsModels
        org={ORG}
        orgsFailed={false}
        providers={{ ok: true, data: [] }}
        models={{ ok: true, data: [] }}
        platformRoles={{ ok: true, data: [] }}
        orgRoles={{ ok: true, data: [] }}
        budget={{ ok: true, data: platform }}
        orgBudget={{ ok: true, data: orgCapped }}
        jobsLink={null}
      />
    </NextIntlClientProvider>,
  );

const daily = () => screen.getByRole("textbox", { name: en.budget.dailyLabel });

beforeEach(() => {
  vi.clearAllMocks();
});

/**
 * DESIGN.md Settings: "Save and discard use the shared sticky bar; leaving a tab with unsaved edits asks first." The
 * org's caps follow it like the platform caps do, so an unsaved org cap is never dropped without a prompt.
 */
describe("Settings org Budget row on the page", () => {
  it("saves an edited org cap through the page's one Save bar", async () => {
    updateOrgBudget.mockResolvedValue({ ...orgCapped, dailyUsd: 3, effectiveDailyUsd: 3 });
    renderPage();
    await userEvent.click(screen.getByRole("tab", { name: ORG.name }));
    expect(daily()).toHaveValue("2");
    await userEvent.clear(daily());
    await userEvent.type(daily(), "3");
    await userEvent.click(screen.getByRole("button", { name: en.agents.save }));
    await vi.waitFor(() =>
      expect(updateOrgBudget).toHaveBeenCalledExactlyOnceWith(ORG.id, { dailyUsd: 3, runUsd: null }, "en"),
    );
  });

  it("asks before leaving the org tab with an unsaved org cap, and discarding restores the saved cap", async () => {
    renderPage();
    await userEvent.click(screen.getByRole("tab", { name: ORG.name }));
    await userEvent.clear(daily());
    await userEvent.type(daily(), "7");
    await userEvent.click(screen.getByRole("tab", { name: en.settings.tabPlatform }));
    expect(screen.getByRole("alertdialog", { name: en.settings.discardTitle })).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: en.settings.keepEditing }));
    expect(daily()).toHaveValue("7");

    await userEvent.click(screen.getByRole("button", { name: en.agents.discard }));
    expect(daily()).toHaveValue("2");
    expect(updateOrgBudget).not.toHaveBeenCalled();
  });
});
