import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api/client";
import type { OrgBudgetStatus } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { formatCost } from "@/lib/format";
import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { SaveBar } from "@/components/ui/SaveBar";
import { combineCaps, saveBarState } from "@/features/settings/save-bar";

import { BudgetNotice } from "./BudgetNotice";
import { OrgBudgetSection } from "./OrgBudgetSection";
import { budgetRefusalOf } from "./refusal";
import { useOrgBudgetDraft } from "./useOrgBudgetDraft";
import { validateOptionalUsd } from "./usd-input";

const refresh = vi.fn();
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));
const updateOrgBudget = vi.fn();
const raiseOrgToday = vi.fn();
const raiseToday = vi.fn();
vi.mock("./api", () => ({
  updateOrgBudget: (...a: unknown[]) => updateOrgBudget(...a),
  raiseOrgToday: (...a: unknown[]) => raiseOrgToday(...a),
  raiseToday: (...a: unknown[]) => raiseToday(...a),
}));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const ORG = "org-1";
const noCap: OrgBudgetStatus = {
  dailyUsd: null,
  runUsd: null,
  todayOverrideUsd: null,
  effectiveDailyUsd: null,
  spentTodayUsd: 0.4321,
  unpricedCallsToday: 0,
  resetsAt: "2026-10-25T00:00:00Z",
};
const capped: OrgBudgetStatus = { ...noCap, dailyUsd: 2, runUsd: 0.4, effectiveDailyUsd: 2 };

function withIntl(node: React.ReactNode, locale: "en" | "vi" = "en") {
  return (
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : vi_}>
      {node}
    </NextIntlClientProvider>
  );
}

/** The same composition SettingsModels uses: the page owns the org draft, and it feeds the page's one Save bar. */
function Harness({ value }: { value: OrgBudgetStatus }) {
  const draft = useOrgBudgetDraft(ORG, value);
  const caps = combineCaps([draft]);
  return (
    <>
      <OrgBudgetSection orgId={ORG} status={{ ok: true, data: value }} draft={draft} />
      <SaveBar
        {...saveBarState({ dirty: false, editable: true, saving: false }, caps)}
        onSave={() => void caps.save()}
        onDiscard={caps.discard}
      />
    </>
  );
}

function FailedLoad() {
  const draft = useOrgBudgetDraft(ORG, null);
  return (
    <OrgBudgetSection
      orgId={ORG}
      status={{ ok: false, message: "core down", requestId: "req_1" }}
      draft={draft}
    />
  );
}

const renderSection = (status: OrgBudgetStatus) => render(withIntl(<Harness value={status} />));
const daily = () => screen.getByRole("textbox", { name: en.budget.dailyLabel });
const run = () => screen.getByRole("textbox", { name: en.budget.runLabel });
const save = () => screen.getByRole("button", { name: en.agents.save });

beforeEach(() => {
  vi.clearAllMocks();
});

describe("OrgBudgetSection", () => {
  it("shows an org without caps as empty fields and says only the platform cap applies", () => {
    renderSection(noCap);
    expect(daily()).toHaveValue("");
    expect(run()).toHaveValue("");
    expect(daily()).toHaveAttribute("placeholder", en.budget.org.noCap);
    expect(screen.getByText(/Used today: \$0\.4321\. This org has no cap of its own\./)).toBeVisible();
    expect(screen.queryByRole("meter")).toBeNull();
    expect(
      screen.queryByRole("button", { name: en.agents.save }),
      "nothing unsaved: the Save bar stays down",
    ).toBeNull();
    expect(screen.queryByRole("button", { name: en.budget.org.clear })).toBeNull();
    expect(screen.queryByRole("button", { name: en.budget.raiseButton })).toBeNull();
  });

  it("saves a daily cap and leaves the run cap empty as null", async () => {
    updateOrgBudget.mockResolvedValue({ ...noCap, dailyUsd: 2, effectiveDailyUsd: 2 });
    renderSection(noCap);
    await userEvent.type(daily(), "2");
    await userEvent.click(save());
    expect(updateOrgBudget).toHaveBeenCalledExactlyOnceWith(ORG, { dailyUsd: 2, runUsd: null }, "en");
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith(en.budget.org.saved));
    expect(refresh).toHaveBeenCalled();
  });

  it("never sends 0 as a cap: 0 is rejected before the request, empty is the way to say no cap", async () => {
    renderSection(capped);
    await userEvent.clear(daily());
    await userEvent.type(daily(), "0");
    expect(screen.getByText(en.budget.errors.tooSmall)).toBeVisible();
    expect(daily()).toBeInvalid();
    expect(save()).toBeDisabled();
    await userEvent.clear(daily());
    expect(screen.queryByText(en.budget.errors.required)).toBeNull();
    expect(save()).toBeEnabled();
    await userEvent.click(save());
    expect(updateOrgBudget).toHaveBeenCalledExactlyOnceWith(ORG, { dailyUsd: null, runUsd: 0.4 }, "en");
  });

  it("clears both caps with one button", async () => {
    updateOrgBudget.mockResolvedValue(noCap);
    renderSection(capped);
    expect(daily()).toHaveValue("2");
    expect(run()).toHaveValue("0.4");
    await userEvent.click(screen.getByRole("button", { name: en.budget.org.clear }));
    expect(updateOrgBudget).toHaveBeenCalledExactlyOnceWith(ORG, { dailyUsd: null, runUsd: null }, "en");
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith(en.budget.org.cleared));
    expect(daily()).toHaveValue("");
    expect(run()).toHaveValue("");
  });

  it("shows core's field rejection until the user edits that field", async () => {
    updateOrgBudget.mockRejectedValueOnce(
      new ApiError(ErrorCode.VALIDATION_FAILED, "invalid", 400, {
        fields: [{ field: "dailyUsd", code: "INVALID" }],
      }),
    );
    renderSection(noCap);
    await userEvent.type(daily(), "1001");
    await userEvent.click(save());
    expect(await screen.findByText(en.budget.errors.serverRejected)).toBeVisible();
    expect(daily()).toBeInvalid();
    await userEvent.type(daily(), "1");
    expect(screen.queryByText(en.budget.errors.serverRejected)).toBeNull();
  });

  it("states the org's own spend against its cap, a raised cap and the reset time", () => {
    renderSection({ ...capped, todayOverrideUsd: 3, effectiveDailyUsd: 3, spentTodayUsd: 1.5 });
    expect(screen.getByRole("meter")).toBeVisible();
    expect(screen.getByText(/Used today: \$1\.50 of \$3\.00/)).toBeVisible();
    expect(screen.getByText(/Resets at 00:00 UTC/)).toBeVisible();
    expect(screen.getByText(/Today's cap was raised to \$3\.00/)).toBeVisible();
  });

  it("raises the org's cap for today through the org route, not the platform's", async () => {
    raiseOrgToday.mockResolvedValue({ ...capped, todayOverrideUsd: 5, effectiveDailyUsd: 5 });
    renderSection(capped);
    await userEvent.click(screen.getByRole("button", { name: en.budget.raiseButton }));
    const field = screen.getByRole("textbox", { name: en.budget.raiseLabel });
    await userEvent.clear(field);
    await userEvent.type(field, "5");
    await userEvent.click(screen.getByRole("button", { name: en.budget.raiseConfirm }));
    expect(raiseOrgToday).toHaveBeenCalledExactlyOnceWith(ORG, 5, "en");
    expect(raiseToday).not.toHaveBeenCalled();
    // The row reads the raised cap from the server: without a refresh it would keep showing the old cap and offer a
    // second raise from it, which core refuses.
    await vi.waitFor(() => expect(refresh).toHaveBeenCalledOnce());
  });

  it("explains why the caps are missing when the load failed", () => {
    render(withIntl(<FailedLoad />));
    expect(screen.getByRole("alert")).toHaveTextContent(en.budget.loadFailed);
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});

describe("validateOptionalUsd", () => {
  const caps = { min: 0.000001 };
  it("treats empty as no cap and keeps every other rule of validateUsd", () => {
    expect(validateOptionalUsd("", caps)).toEqual({ ok: true, value: null });
    expect(validateOptionalUsd("   ", caps)).toEqual({ ok: true, value: null });
    expect(validateOptionalUsd("2,5", caps)).toEqual({ ok: true, value: 2.5 });
    expect(validateOptionalUsd("0", caps)).toEqual({ ok: false, problem: "tooSmall" });
    expect(validateOptionalUsd("abc", caps)).toEqual({ ok: false, problem: "invalid" });
  });
});

const orgDetails = { spentUsd: 1.5, limitUsd: 1, resetsAt: "2026-10-25T00:00:00Z", scope: "org" as const };

describe("budgetRefusalOf scope", () => {
  const refusal = (details: Record<string, unknown>) =>
    budgetRefusalOf(new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, details));
  it("reads the scope core names", () => {
    expect(refusal(orgDetails)?.scope).toBe("org");
    expect(refusal({ ...orgDetails, scope: "platform" })?.scope).toBe("platform");
  });
  it("treats a refusal without a scope as the platform's and refuses an unknown scope", () => {
    const legacy = { spentUsd: 1.5, limitUsd: 1, resetsAt: orgDetails.resetsAt };
    expect(refusal(legacy)?.scope).toBe("platform");
    expect(refusal({ ...orgDetails, scope: "tenant" })).toBeUndefined();
  });
});

describe("BudgetNotice for an org refusal", () => {
  it("says the org used its own budget, in English and in Vietnamese", () => {
    const { unmount } = render(
      withIntl(<BudgetNotice details={orgDetails} orgId={ORG} onRaised={vi.fn()} />),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      `Your org used ${formatCost(1.5, "en")} of ${formatCost(1, "en")} today. The org budget resets at 00:00 UTC.`,
    );
    unmount();
    render(withIntl(<BudgetNotice details={orgDetails} orgId={ORG} onRaised={vi.fn()} />, "vi"));
    expect(screen.getByRole("alert")).toHaveTextContent(
      `Tổ chức đã dùng ${formatCost(1.5, "vi")} / ${formatCost(1, "vi")} hôm nay. Ngân sách của tổ chức đặt lại lúc 00:00 UTC.`.replace(
        /\s/g,
        " ",
      ),
    );
  });

  it("raises the org's cap through the org route", async () => {
    raiseOrgToday.mockResolvedValue({ ...capped, todayOverrideUsd: 3, effectiveDailyUsd: 3 });
    const onRaised = vi.fn();
    render(withIntl(<BudgetNotice details={orgDetails} orgId={ORG} onRaised={onRaised} />));
    await userEvent.click(screen.getByRole("button", { name: en.budget.raiseButton }));
    await userEvent.click(screen.getByRole("button", { name: en.budget.raiseConfirm }));
    expect(raiseOrgToday).toHaveBeenCalledExactlyOnceWith(ORG, 2, "en");
    expect(raiseToday).not.toHaveBeenCalled();
    await vi.waitFor(() => expect(onRaised).toHaveBeenCalledOnce());
  });

  it("offers no raise for an org refusal when the chat has no org to raise for", () => {
    render(withIntl(<BudgetNotice details={orgDetails} onRaised={vi.fn()} />));
    expect(screen.queryByRole("button", { name: en.budget.raiseButton })).toBeNull();
  });
});
