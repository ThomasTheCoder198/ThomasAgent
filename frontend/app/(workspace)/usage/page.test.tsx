import { act, render, screen, waitFor, within } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";

const mocks = vi.hoisted(() => ({
  getCurrentOrg: vi.fn(),
  loadUsage: vi.fn(),
  loadIngestSummary: vi.fn(),
}));

vi.mock("@/features/orgs/server", () => ({ getCurrentOrg: mocks.getCurrentOrg }));
vi.mock("@/features/usage/server", () => ({ loadUsage: mocks.loadUsage }));
vi.mock("@/features/jobs/server", () => ({ loadIngestSummary: mocks.loadIngestSummary }));
vi.mock("@/features/jobs/server-sections", () => ({
  safeSectionRead: (read: Promise<unknown>) => read,
  UsageIngestSection: ({ summary }: { summary: Promise<unknown> }) => {
    throw summary;
  },
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));

import UsagePage from "./page";

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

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

describe("UsagePage streaming", () => {
  beforeEach(() => {
    mocks.getCurrentOrg.mockResolvedValue({ org: { id: "org-1", name: "Demo" } });
    mocks.loadUsage.mockResolvedValue({ ok: true, data: {} });
  });

  it("starts ingest before core resolves and renders Usage while ingest is pending", async () => {
    const core = deferred<{ ok: true; data: typeof usageSummary }>();
    const ingest = deferred<unknown>();
    mocks.loadUsage.mockReturnValue(core.promise);
    mocks.loadIngestSummary.mockReturnValue(ingest.promise);
    const pagePromise = UsagePage({ searchParams: Promise.resolve({}) });
    let pageResolved = false;
    void pagePromise.then(() => {
      pageResolved = true;
    });

    await waitFor(() => expect(mocks.loadIngestSummary).toHaveBeenCalledWith("org-1"));
    expect(mocks.loadUsage).toHaveBeenCalledTimes(1);
    expect(pageResolved).toBe(false);

    await act(async () => core.resolve({ ok: true, data: usageSummary }));
    const page = await pagePromise;
    const rendered = render(
      <NextIntlClientProvider locale="en" messages={en}>
        {page}
      </NextIntlClientProvider>,
    );

    expect(screen.getByRole("heading", { name: en.usage.title })).toBeInTheDocument();
    const fallback = screen.getByRole("status");
    expect(within(fallback).getByText(en.jobs.ingest.loading)).toBeInTheDocument();
    expect(fallback.querySelector('[data-slot="skeleton"]')).toBeInTheDocument();
    rendered.unmount();
  });
});
