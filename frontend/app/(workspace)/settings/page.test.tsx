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
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn() }),
  notFound: () => {
    throw new Error("not found");
  },
}));
vi.mock("next-intl/server", () => ({ getTranslations: async () => (key: string) => key }));
vi.mock("@/features/jobs/server-sections", () => ({
  safeSectionRead: (read: Promise<unknown>) => read,
  SettingsJobsSection: ({ deadLetters }: { deadLetters: Promise<unknown> }) => {
    throw deadLetters;
  },
}));

import { SettingsTabs } from "@/features/settings/components/SettingsTabs";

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
    expect(mocks.getSettingsData).toHaveBeenCalledWith("org-1", expect.anything());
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

  it("shows a member without members.read the 404 state and loads nothing", async () => {
    access.current = { isPlatformAdmin: false, permissions: ["chat.use"] };
    try {
      await expect(SettingsPage()).rejects.toThrow("not found");
      expect(mocks.getSettingsData).not.toHaveBeenCalled();
      expect(mocks.loadDeadLetters).not.toHaveBeenCalled();
    } finally {
      access.current = { isPlatformAdmin: true, permissions: [] };
    }
  });

  it("gives a member with members.read the Members tab only, with no platform loaders", async () => {
    access.current = { isPlatformAdmin: false, permissions: ["members.read"] };
    try {
      const page = await SettingsPage();
      expect(page.type).toBe(SettingsTabs);
      expect(page.props.initialId).toBe("members");
      expect(page.props.tabs.map((tab: { id: string }) => tab.id)).toEqual(["members"]);
      // The Members section needs the org and who is signed in, so their own row has no actions.
      expect(page.props.tabs[0].panel.props).toMatchObject({ orgId: "org-1", selfEmail: "me@example.test" });
      expect(mocks.getSettingsData).not.toHaveBeenCalled();
      expect(mocks.loadDeadLetters).not.toHaveBeenCalled();
    } finally {
      access.current = { isPlatformAdmin: true, permissions: [] };
    }
  });

  it("falls back to Members when a member asks for the models tab, still without platform loaders", async () => {
    access.current = { isPlatformAdmin: false, permissions: ["members.read"] };
    try {
      const page = await SettingsPage({ searchParams: Promise.resolve({ tab: "models", scope: "org" }) });
      expect(page.props.initialId).toBe("members");
      expect(mocks.getSettingsData).not.toHaveBeenCalled();
      expect(mocks.loadDeadLetters).not.toHaveBeenCalled();
    } finally {
      access.current = { isPlatformAdmin: true, permissions: [] };
    }
  });

  it("gives the admin both tabs in order and opens the one asked for", async () => {
    mocks.getSettingsData.mockResolvedValue(settingsData);
    mocks.loadDeadLetters.mockResolvedValue({ ok: true, data: [] });
    const open = async (searchParams?: { tab?: string; scope?: string }) =>
      SettingsPage({ searchParams: searchParams && Promise.resolve(searchParams) });
    const plain = await open();
    expect(plain.props.tabs.map((tab: { id: string }) => tab.id)).toEqual(["models", "members"]);
    expect(plain.props.initialId).toBe("models");
    expect((await open({ tab: "members" })).props.initialId).toBe("members");
    // Old links keep working: ?scope=org opens the models tab, and the scope reaches it.
    const scoped = await open({ scope: "org" });
    expect(scoped.props.initialId).toBe("models");
    expect(scoped.props.tabs[0].panel.props.initialTab).toBe("org");
  });
});

const access = vi.hoisted(() => ({ current: { isPlatformAdmin: true, permissions: [] as string[] } }));
vi.mock("@/features/auth/session", () => ({
  getMe: async () => ({
    user: { id: "u1", email: "me@example.test", displayName: "Me" },
    kind: "member",
    memberships: [],
  }),
}));
vi.mock("@/lib/permissions/server", () => ({
  getAccess: async () => access.current,
  requireCan: async () => access.current,
}));
