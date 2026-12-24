import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { apiFetchPage } from "@/lib/api/client";
import type { UsageSummary, UsageTotals } from "@/lib/core/types";
import { cursorPath } from "@/lib/pagination";
import en from "@/messages/en.json";

import { usagePath } from "./contract";
import { collectUsage } from "./details";
import { presetOf, presetRange, rangeFromParams, usageHref, usageQuery } from "./usage-range";
import { UsageFailed } from "./UsageFailed";
import { UsageView } from "./UsageView";

const push = vi.fn();
const refresh = vi.fn();
vi.mock("@/features/orgs/api", () => ({
  listOrganizationsPage: () => async () => ({
    data: [{ id: "org-1", name: "Công ty Demo", ragxStatus: "ready" }],
    page: { cursor: null },
  }),
}));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push, refresh }) }));

const TODAY = "2026-10-24";
const range = { from: "2026-10-22", to: "2026-10-25" };

const summary: UsageSummary = {
  from: "2026-10-22T00:00:00Z",
  to: "2026-10-25T00:00:00Z",
  totalCostUsd: 1.75,
  unpricedCalls: 2,
  byDay: [
    { day: "2026-10-22T00:00:00Z", costUsd: 0.5, inputTokens: 4000, outputTokens: 900, calls: 6 },
    { day: "2026-10-24T00:00:00Z", costUsd: 1.25, inputTokens: 9000, outputTokens: 2100, calls: 11 },
  ],
  byModel: [
    {
      provider: "openrouter",
      modelRef: "vendor/big-model",
      costUsd: 1.5,
      calls: 13,
      errorCalls: 1,
      p95DurationMs: 2400,
    },
    {
      provider: "openrouter",
      modelRef: "vendor/small-model",
      costUsd: 0.25,
      calls: 2,
      errorCalls: 0,
      p95DurationMs: 600,
    },
    {
      provider: "local",
      modelRef: "unpriced-model",
      costUsd: 0,
      calls: 2,
      errorCalls: 0,
      p95DurationMs: 800,
    },
  ],
  byRole: [
    { role: "chat.default", costUsd: 1.6, calls: 9 },
    { role: "decision", costUsd: 0.15, calls: 8 },
  ],
  toolErrorRate: [{ tool: "kb_search", calls: 20, errors: 3 }],
};

function show(over: Partial<UsageSummary> = {}, orgId: string | null = null) {
  return render(
    <NextIntlClientProvider locale="en" messages={en}>
      <UsageView
        summary={{ ...summary, ...over }}
        range={range}
        today={TODAY}
        org={{ id: "org-1", name: "Công ty Demo" }}
        selected={orgId ? { id: "org-1", name: "Công ty Demo" } : null}
        orgId={orgId}
      />
    </NextIntlClientProvider>,
  );
}

describe("UsageView", () => {
  it("renders totals, chart bars and tables", () => {
    const { container } = show();
    expect(screen.getByRole("heading", { level: 1, name: en.usage.title })).toBeVisible();
    // The one hero figure, then the calls and tokens it is made of.
    expect(screen.getByText("$1.75")).toBeVisible();
    expect(screen.getByText("17")).toBeVisible();
    expect(screen.getByText("13,000 / 3,000")).toBeVisible();

    // One bar per day that cost something; the empty day draws none.
    expect(container.querySelectorAll('[data-slot="cost-bar"]')).toHaveLength(2);
    const dayTable = screen.getByRole("table", { name: en.usage.chartTable });
    expect(within(dayTable).getAllByRole("row")).toHaveLength(4);

    const models = screen.getByRole("table", { name: en.usage.byModel });
    expect(within(models).getByText("vendor/big-model")).toBeVisible();
    expect(within(models).getByText("2,400 ms")).toBeVisible();
    const roles = screen.getByRole("table", { name: en.usage.byRole });
    expect(within(roles).getByText("chat.default")).toBeVisible();
    const tools = screen.getByRole("table", { name: en.usage.byTool });
    expect(within(tools).getByText("15%")).toBeVisible();
  });

  it("never shows a confident $0.00 next to unpriced calls (R3)", () => {
    show();
    expect(screen.getByText(/2 calls have an unknown cost/)).toBeVisible();
    const models = screen.getByRole("table", { name: en.usage.byModel });
    expect(within(models).getByText(en.common.costUnknown)).toBeVisible();
    const roles = screen.getByRole("table", { name: en.usage.byRole });
    // A day without calls is not a price: it reads as a dash, not as zero dollars.
    const dayTable = screen.getByRole("table", { name: en.usage.chartTable });
    expect(within(dayTable).getAllByText("–").length).toBeGreaterThan(0);
    // (The chart's own axis starts at $0.00; that is a scale, not a cost.)
    for (const table of [models, roles, dayTable]) expect(within(table).queryByText("$0.00")).toBeNull();
  });

  it("shows a real zero when nothing is unpriced", () => {
    show({
      unpricedCalls: 0,
      byModel: [
        { provider: "local", modelRef: "free", costUsd: 0, calls: 4, errorCalls: 0, p95DurationMs: 90 },
      ],
    });
    const models = screen.getByRole("table", { name: en.usage.byModel });
    expect(within(models).getByText("$0.00")).toBeVisible();
  });

  it("has an empty state for a range with no calls, and keeps the filters", () => {
    show({ totalCostUsd: 0, unpricedCalls: 0, byDay: [], byModel: [], byRole: [], toolErrorRate: [] });
    expect(screen.getByRole("heading", { name: en.usage.emptyTitle })).toBeVisible();
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.getByRole("radiogroup", { name: en.usage.rangeLabel })).toBeVisible();
  });

  it("moves the range and the org filter through the URL", async () => {
    push.mockClear();
    show();
    await userEvent.click(screen.getByRole("radio", { name: en.usage.preset30 }));
    expect(push).toHaveBeenLastCalledWith("/usage?from=2026-09-25&to=2026-10-25");
    await userEvent.click(screen.getByRole("button", { name: /All orgs/ }));
    await userEvent.click(await screen.findByRole("option", { name: "Công ty Demo" }));
    expect(push).toHaveBeenLastCalledWith("/usage?from=2026-10-22&to=2026-10-25&orgId=org-1");
  });

  it("marks the preset the current range equals", () => {
    show();
    expect(screen.getByRole("radio", { name: en.usage.preset7 })).not.toBeChecked();
  });
});

describe("usage-range", () => {
  it("builds the three presets from today's UTC date (to is exclusive)", () => {
    expect(presetRange("7d", TODAY)).toEqual({ from: "2026-10-18", to: "2026-10-25" });
    expect(presetRange("30d", TODAY)).toEqual({ from: "2026-09-25", to: "2026-10-25" });
    expect(presetRange("month", TODAY)).toEqual({ from: "2026-10-01", to: "2026-10-25" });
    expect(presetOf({ from: "2026-10-18", to: "2026-10-25" }, TODAY)).toBe("7d");
    expect(presetOf(range, TODAY)).toBeUndefined();
  });

  it("falls back to 30 days when the params are missing, half-given, invalid or backwards", () => {
    const fallback = presetRange("30d", TODAY);
    expect(rangeFromParams({}, TODAY)).toEqual(fallback);
    expect(rangeFromParams({ from: "2026-10-01" }, TODAY)).toEqual(fallback);
    expect(rangeFromParams({ from: "nope", to: "2026-10-01" }, TODAY)).toEqual(fallback);
    expect(rangeFromParams({ from: "2026-10-05", to: "2026-10-01" }, TODAY)).toEqual(fallback);
    expect(rangeFromParams({ from: "2026-01-01", to: "2026-10-01" }, TODAY)).toEqual({
      from: "2026-01-01",
      to: "2026-10-01",
    });
    expect(rangeFromParams({ from: "2026-10-01", to: "2026-10-05" }, TODAY)).toEqual({
      from: "2026-10-01",
      to: "2026-10-05",
    });
  });

  it("writes UTC midnights to the API and omits an empty org", () => {
    expect(usageQuery(range, null)).toBe("from=2026-10-22T00%3A00%3A00Z&to=2026-10-25T00%3A00%3A00Z");
    expect(usageQuery(range, "org 1")).toContain("&orgId=org%201");
    expect(usageHref(range, null)).toBe("/usage?from=2026-10-22&to=2026-10-25");
  });
});

describe("UsageFailed", () => {
  const failed = (refused: boolean) =>
    render(
      <NextIntlClientProvider locale="en" messages={en}>
        <UsageFailed
          message="The request data is invalid."
          requestId="req_1"
          refused={refused}
          range={range}
          today={TODAY}
          org={null}
          selected={null}
          orgId={null}
        />
      </NextIntlClientProvider>,
    );

  it("shows core's own message for a refused range, keeps the presets and offers no Retry", async () => {
    push.mockClear();
    failed(true);
    expect(screen.getByText("The request data is invalid.")).toBeVisible();
    expect(screen.getByText(/req_1/)).toBeVisible();
    expect(screen.queryByRole("button", { name: en.common.retry })).toBeNull();
    await userEvent.click(screen.getByRole("radio", { name: en.usage.preset7 }));
    expect(push).toHaveBeenCalledWith(usageHref(presetRange("7d", TODAY), null));
  });

  it("offers Retry for a failure that can pass", async () => {
    refresh.mockClear();
    failed(false);
    await userEvent.click(screen.getByRole("button", { name: en.common.retry }));
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("radio", { name: en.usage.preset30 })).toBeVisible();
  });
});

describe("collectUsage", () => {
  it("follows the cursor of the range and org it was asked for", async () => {
    const fetchMock = vi.fn(async (url: string) => {
      const cursor = new URL(url, "http://core").searchParams.get("cursor");
      const first = cursor === null;
      const data = first
        ? { ...summary, byDay: summary.byDay.slice(0, 1), byModel: [], byRole: [], toolErrorRate: [] }
        : { ...summary, byDay: summary.byDay.slice(1) };
      return new Response(
        JSON.stringify({
          data,
          meta: { requestId: "r", page: { cursor: first ? "next" : null, limit: 100 } },
        }),
        { status: 200 },
      );
    });
    vi.stubGlobal("fetch", fetchMock);
    const path = usagePath(range, "org-1");
    await expect(
      collectUsage((cursor) => apiFetchPage<UsageTotals>(cursorPath(path, cursor))),
    ).resolves.toEqual(summary);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      "/api/v1/usage?from=2026-10-22T00%3A00%3A00Z&to=2026-10-25T00%3A00%3A00Z&orgId=org-1",
    );
    vi.unstubAllGlobals();
  });
});

// These tests drive the controls as the platform admin; member gating is tested in permissions-gating tests.
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
