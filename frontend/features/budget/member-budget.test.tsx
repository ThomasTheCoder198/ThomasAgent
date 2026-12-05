import { render, renderHook, screen, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { AsAdmin, AsMember, presetSet } from "@/lib/permissions/testing";
import en from "@/messages/en.json";

import { BudgetNotice } from "./BudgetNotice";
import { budgetRefusalOf } from "./refusal";
import { useRunCap } from "./useRunCap";

const getBudget = vi.fn();
vi.mock("./api", () => ({ getBudget: (...a: unknown[]) => getBudget(...a) }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn() }) }));

const intl = (node: React.ReactNode) => (
  <NextIntlClientProvider locale="en" messages={en}>
    {node}
  </NextIntlClientProvider>
);

/** Core keeps only `details.scope` of a refusal for a member without `usage.read` (D12). */
const scopeOnly = new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, { scope: "org" });

describe("budget refusal for a member", () => {
  it("parses a refusal that carries the scope only", () => {
    expect(budgetRefusalOf(scopeOnly)).toEqual({ scope: "org", amountsHidden: true });
  });

  it("still rejects amounts that are present but broken", () => {
    const broken = new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, { scope: "org", spentUsd: "no" });
    expect(budgetRefusalOf(broken)).toBeUndefined();
  });

  it("says to contact an administrator, with no amounts and no raise button", () => {
    const details = budgetRefusalOf(scopeOnly)!;
    render(
      intl(
        <AsMember codes={presetSet("chat_only")}>
          <BudgetNotice details={details} orgId="o1" onRaised={vi.fn()} />
        </AsMember>,
      ),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Today's budget is used up. Contact an administrator.",
    );
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByText(/\$/)).toBeNull();
  });

  it("offers no raise button to a member even when the amounts are shown (usage.read)", () => {
    render(
      intl(
        <AsMember codes={[...presetSet("chat_only"), "usage.read"]}>
          <BudgetNotice
            details={{ scope: "org", spentUsd: 2, limitUsd: 2, resetsAt: "2026-12-06T00:00:00Z" }}
            orgId="o1"
            onRaised={vi.fn()}
          />
        </AsMember>,
      ),
    );
    expect(screen.queryByRole("button")).toBeNull();
  });
});

describe("useRunCap", () => {
  it("never reads the budget for a member", async () => {
    getBudget.mockReset().mockResolvedValue({ runUsd: 1 });
    const { result } = renderHook(() => useRunCap(), {
      wrapper: ({ children }) => intl(<AsMember codes={presetSet("org_admin")}>{children}</AsMember>),
    });
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(getBudget).not.toHaveBeenCalled();
    expect(result.current).toBeUndefined();
  });

  it("reads it for the admin", async () => {
    getBudget.mockReset().mockResolvedValue({ runUsd: 1 });
    const { result } = renderHook(() => useRunCap(), {
      wrapper: ({ children }) => intl(<AsAdmin>{children}</AsAdmin>),
    });
    await waitFor(() => expect(result.current).toBe(1));
  });
});
