import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";

const mocks = vi.hoisted(() => ({
  getCurrentOrg: vi.fn(),
  getOrganization: vi.fn(),
  loadUsage: vi.fn(),
}));

vi.mock("@/features/orgs/server", () => ({
  getCurrentOrg: mocks.getCurrentOrg,
  getOrganization: mocks.getOrganization,
}));
vi.mock("@/features/usage/server", () => ({ loadUsage: mocks.loadUsage }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));

import UsagePage from "./page";

const usageSummary = {
  from: "2026-10-01T00:00:00Z",
  to: "2026-10-28T00:00:00Z",
  totalCostUsd: 0,
  unpricedCalls: 0,
  byDay: [],
  byModel: [],
  byRole: [],
  toolErrorRate: [],
};

function show(page: Awaited<ReturnType<typeof UsagePage>>) {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      {page}
    </NextIntlClientProvider>,
  );
}

describe("UsagePage", () => {
  beforeEach(() => {
    mocks.getCurrentOrg.mockResolvedValue({ org: { id: "org-1", name: "Demo" } });
    mocks.getOrganization.mockReset();
    mocks.loadUsage.mockResolvedValue({ ok: true, data: usageSummary });
  });

  it("renders cost only: no document-ingest section", async () => {
    show(await UsagePage({ searchParams: Promise.resolve({}) }));
    expect(screen.getByRole("heading", { name: en.usage.title })).toBeInTheDocument();
    expect(screen.queryByText("Document ingest")).toBeNull();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("filters to any org in the address, looked up by id, not only the current one", async () => {
    mocks.getOrganization.mockResolvedValue({ id: "org-9", name: "Far away org" });
    show(await UsagePage({ searchParams: Promise.resolve({ orgId: "org-9" }) }));
    expect(mocks.loadUsage).toHaveBeenCalledWith(expect.anything(), "org-9");
    expect(screen.getByRole("button", { name: /Far away org/ })).toBeVisible();
  });

  it("treats an org id core does not know as every org", async () => {
    mocks.getOrganization.mockResolvedValue(null);
    await UsagePage({ searchParams: Promise.resolve({ orgId: "nope" }) });
    expect(mocks.loadUsage).toHaveBeenCalledWith(expect.anything(), null);
  });

  it("locks a member to the org they are working in and never looks another org up", async () => {
    access.current = { isPlatformAdmin: false, permissions: ["usage.read"] };
    try {
      mocks.getOrganization.mockResolvedValue({ id: "org-9", name: "Far away org" });
      show(await UsagePage({ searchParams: Promise.resolve({ orgId: "org-9" }) }));
      expect(mocks.loadUsage).toHaveBeenCalledWith(expect.anything(), "org-1");
      expect(mocks.getOrganization).not.toHaveBeenCalled();
    } finally {
      access.current = { isPlatformAdmin: true, permissions: [] };
    }
  });
});

const access = vi.hoisted(() => ({ current: { isPlatformAdmin: true, permissions: [] as string[] } }));
vi.mock("@/lib/permissions/server", () => ({
  getAccess: async () => access.current,
  requireCan: async () => access.current,
}));

vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
