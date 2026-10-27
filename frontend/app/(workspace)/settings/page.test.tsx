import { act, render, screen, waitFor, within } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";

const mocks = vi.hoisted(() => ({
  getCurrentOrg: vi.fn(),
  getSettingsData: vi.fn(),
  loadDeadLetters: vi.fn(),
}));

vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: mocks.getCurrentOrg }));
vi.mock("@/features/settings/server", () => ({ getSettingsData: mocks.getSettingsData }));
vi.mock("@/features/jobs/server", () => ({ loadDeadLetters: mocks.loadDeadLetters }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));
vi.mock("@/features/jobs/server-sections", () => ({
  safeSectionRead: (read: Promise<unknown>) => read,
  SettingsJobsSection: ({ deadLetters }: { deadLetters: Promise<unknown> }) => {
    throw deadLetters;
  },
}));

import SettingsPage from "./page";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

const settingsData = {
  providers: { ok: true, data: [] },
  models: [],
  platformRoles: { ok: true, data: [] },
  orgRoles: { ok: true, data: [] },
  budget: {
    ok: true,
    data: {
      dailyUsd: 5,
      runUsd: 0.5,
      todayOverrideUsd: null,
      effectiveDailyUsd: 5,
      spentTodayUsd: 0,
      unpricedCallsToday: 0,
      resetsAt: "2026-10-28T00:00:00Z",
    },
  },
};

describe("SettingsPage streaming", () => {
  beforeEach(() => {
    mocks.getCurrentOrg.mockResolvedValue({ org: { id: "org-1", name: "Demo" }, failed: false });
    mocks.getSettingsData.mockResolvedValue({
      providers: { ok: true, data: [] },
      models: [],
      platformRoles: { ok: true, data: [] },
      orgRoles: { ok: true, data: [] },
      budget: { ok: true, data: {} },
    });
  });

  it("starts the Jobs read before core resolves and renders Settings while Jobs is pending", async () => {
    const core = deferred<typeof settingsData>();
    const jobs = deferred<unknown>();
    mocks.getSettingsData.mockReturnValue(core.promise);
    mocks.loadDeadLetters.mockReturnValue(jobs.promise);
    const pagePromise = SettingsPage();
    let pageResolved = false;
    void pagePromise.then(() => {
      pageResolved = true;
    });

    await waitFor(() => expect(mocks.loadDeadLetters).toHaveBeenCalledWith("org-1"));
    expect(mocks.getSettingsData).toHaveBeenCalledWith("org-1");
    expect(pageResolved).toBe(false);

    await act(async () => core.resolve(settingsData));
    const page = await pagePromise;
    const rendered = render(
      <NextIntlClientProvider locale="en" messages={en}>
        {page}
      </NextIntlClientProvider>,
    );

    expect(screen.getByRole("heading", { name: en.settings.title })).toBeInTheDocument();
    const fallback = screen.getByRole("status");
    expect(within(fallback).getByText(en.jobs.settings.loading)).toBeInTheDocument();
    expect(fallback.querySelector('[data-slot="skeleton"]')).toBeInTheDocument();
    rendered.unmount();
  });
});
