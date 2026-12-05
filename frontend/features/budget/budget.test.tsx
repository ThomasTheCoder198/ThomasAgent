import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import { SaveBar } from "@/components/ui/SaveBar";
import { ApiError } from "@/lib/api/client";
import type { BudgetStatus } from "@/lib/core/types";
import { ErrorCode } from "@/lib/errors/codes.gen";
import { formatCost } from "@/lib/format";
import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { BudgetNotice } from "./BudgetNotice";
import { BudgetSection } from "./BudgetSection";
import { budgetRefusalOf } from "./refusal";
import { RaiseTodayDialog } from "./RaiseTodayDialog";
import { useBudgetDraft } from "./useBudgetDraft";
import { saveBarState } from "@/features/settings/save-bar";
import { validateUsd } from "./usd-input";

const refresh = vi.fn();
vi.mock("@/lib/permissions/useCan", () => import("@/lib/permissions/test-admin"));
vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh }) }));
const updateBudget = vi.fn();
const raiseToday = vi.fn();
vi.mock("./api", () => ({
  updateBudget: (...a: unknown[]) => updateBudget(...a),
  raiseToday: (...a: unknown[]) => raiseToday(...a),
}));
const notify = { success: vi.fn(), error: vi.fn() };
vi.mock("@/lib/useNotify", () => ({ useNotify: () => notify }));

const status: BudgetStatus = {
  dailyUsd: 5,
  runUsd: 0.5,
  todayOverrideUsd: null,
  effectiveDailyUsd: 5,
  spentTodayUsd: 1.2345,
  unpricedCallsToday: 0,
  resetsAt: "2026-10-25T00:00:00Z",
};

/** The same composition SettingsModels uses: the section's draft feeds the page's one shared SaveBar. */
function Harness({ value = status }: { value?: BudgetStatus }) {
  const draft = useBudgetDraft(value);
  return (
    <>
      <BudgetSection status={{ ok: true, data: value }} draft={draft} />
      <SaveBar
        {...saveBarState({ dirty: false, editable: true, saving: false }, draft)}
        saving={draft.saving}
        onSave={() => void draft.save()}
        onDiscard={draft.discard}
      />
    </>
  );
}

function withIntl(node: React.ReactNode, locale: "en" | "vi" = "en") {
  return (
    <NextIntlClientProvider locale={locale} messages={locale === "en" ? en : vi_}>
      {node}
    </NextIntlClientProvider>
  );
}

const daily = () => screen.getByRole("textbox", { name: en.budget.dailyLabel });
const run = () => screen.getByRole("textbox", { name: en.budget.runLabel });
const save = () => screen.getByRole("button", { name: en.agents.save });

describe("BudgetSection", () => {
  it("saves both caps", async () => {
    updateBudget.mockResolvedValue({ ...status, dailyUsd: 6, runUsd: 0.4, effectiveDailyUsd: 6 });
    render(withIntl(<Harness />));
    expect(daily()).toHaveValue("5");
    expect(run()).toHaveValue("0.5");
    await userEvent.clear(daily());
    await userEvent.type(daily(), "6");
    await userEvent.clear(run());
    await userEvent.type(run(), "0,4");
    await userEvent.click(save());
    expect(updateBudget).toHaveBeenCalledExactlyOnceWith({ dailyUsd: 6, runUsd: 0.4 }, "en");
    await vi.waitFor(() => expect(notify.success).toHaveBeenCalledWith(en.budget.saved));
    expect(refresh).toHaveBeenCalled();
  });

  it("disables Save with a field message for 0 and empty", async () => {
    updateBudget.mockClear();
    render(withIntl(<Harness />));
    await userEvent.clear(daily());
    await userEvent.type(daily(), "0");
    expect(screen.getByText(en.budget.errors.tooSmall)).toBeVisible();
    expect(save()).toBeDisabled();
    expect(daily()).toBeInvalid();

    await userEvent.clear(daily());
    expect(screen.getByText(en.budget.errors.required)).toBeVisible();
    expect(save()).toBeDisabled();

    expect(updateBudget).not.toHaveBeenCalled();
  });

  it("shows core's field rejection and keeps Save enabled until the user edits", async () => {
    updateBudget.mockRejectedValueOnce(
      new ApiError(ErrorCode.VALIDATION_FAILED, "invalid", 400, {
        fields: [{ field: "dailyUsd", code: "INVALID" }],
      }),
    );
    render(withIntl(<Harness />));
    await userEvent.clear(daily());
    await userEvent.type(daily(), "1001");
    await userEvent.click(save());
    expect(await screen.findByText(en.budget.errors.serverRejected)).toBeVisible();
    expect(daily()).toBeInvalid();
    expect(save()).toBeEnabled();
    expect(daily()).toHaveValue("1001");
    await userEvent.clear(daily());
    await userEvent.type(daily(), "1002");
    expect(screen.queryByText(en.budget.errors.serverRejected)).toBeNull();
    expect(save()).toBeEnabled();

    updateBudget.mockRejectedValueOnce(
      new ApiError(ErrorCode.VALIDATION_FAILED, "invalid", 400, {
        fields: [{ field: "runUsd", code: "INVALID" }],
      }),
    );
    await userEvent.clear(run());
    await userEvent.type(run(), "1001");
    await userEvent.click(save());
    expect(await screen.findAllByText(en.budget.errors.serverRejected)).toHaveLength(1);
    expect(run()).toBeInvalid();
    expect(daily()).not.toBeInvalid();
  });

  it("states today's spend against the effective cap, the reset time and any unpriced calls", () => {
    render(
      withIntl(
        <Harness value={{ ...status, todayOverrideUsd: 8, effectiveDailyUsd: 8, unpricedCallsToday: 3 }} />,
      ),
    );
    expect(screen.getByText(/Used today: \$1\.2345 of \$8\.00/)).toBeVisible();
    expect(screen.getByText(/Resets at 00:00 UTC/)).toBeVisible();
    expect(screen.getByText(/Today's cap was raised to \$8\.00/)).toBeVisible();
    expect(screen.getByText(/3 calls today have an unknown cost/)).toBeVisible();
  });

  it("does not count an untouched saved cap as an unsaved edit", () => {
    render(withIntl(<Harness value={{ ...status, dailyUsd: 2000, effectiveDailyUsd: 2000 }} />));
    expect(daily()).toHaveValue("2000");
    expect(screen.queryByRole("button", { name: en.agents.save })).toBeNull();
  });

  it("shows why the caps are missing instead of empty fields when the load failed", () => {
    function Failed() {
      const draft = useBudgetDraft(null);
      return <BudgetSection status={{ ok: false, message: "core down", requestId: "req_1" }} draft={draft} />;
    }
    render(withIntl(<Failed />));
    expect(screen.getByRole("alert")).toHaveTextContent(en.budget.loadFailed);
    expect(screen.getByText("core down")).toBeVisible();
    expect(screen.queryByRole("textbox")).toBeNull();
  });
});

describe("validateUsd", () => {
  const caps = { min: 0.000001 };
  it("accepts a dot or a comma and keeps small run caps", () => {
    expect(validateUsd("0.0001", caps)).toEqual({ ok: true, value: 0.0001 });
    expect(validateUsd(" 2,5 ", caps)).toEqual({ ok: true, value: 2.5 });
  });
  it("names the problem", () => {
    expect(validateUsd("", caps)).toEqual({ ok: false, problem: "required" });
    expect(validateUsd("abc", caps)).toEqual({ ok: false, problem: "invalid" });
    expect(validateUsd("-1", caps)).toEqual({ ok: false, problem: "invalid" });
    expect(validateUsd("0", caps)).toEqual({ ok: false, problem: "tooSmall" });
    expect(validateUsd("9".repeat(400), caps)).toEqual({ ok: false, problem: "invalid" });
  });
  it("compares at the ledger's six decimals so a cent above the cap is enough", () => {
    expect(validateUsd("5.01", { min: 5 + 0.01 })).toEqual({ ok: true, value: 5.01 });
  });
});

const details = {
  spentUsd: 5.0123,
  limitUsd: 5,
  resetsAt: "2026-10-25T00:00:00Z",
  scope: "platform" as const,
};

describe("BudgetNotice", () => {
  it("shows spent, limit and reset time in English", () => {
    render(withIntl(<BudgetNotice details={details} onRaised={vi.fn()} />));
    expect(screen.getByRole("alert")).toHaveTextContent(
      `Used ${formatCost(5.0123, "en")} of ${formatCost(5, "en")} today. The budget resets at 00:00 UTC.`,
    );
    expect(screen.getByText("Today's budget is used up.")).toBeVisible();
  });

  it("shows the same facts in Vietnamese", () => {
    render(withIntl(<BudgetNotice details={details} onRaised={vi.fn()} />, "vi"));
    expect(screen.getByRole("alert")).toHaveTextContent(
      // Intl puts a no-break space before "US$"; the DOM text is whitespace-normalised, so the expectation is too.
      `Đã dùng ${formatCost(5.0123, "vi")} / ${formatCost(5, "vi")} hôm nay. Ngân sách đặt lại lúc 00:00 UTC.`.replace(
        /\s/g,
        " ",
      ),
    );
    expect(screen.getByRole("button", { name: "Nâng trần hôm nay" })).toBeVisible();
  });

  it("opens the raise dialog from its button", async () => {
    render(withIntl(<BudgetNotice details={details} onRaised={vi.fn()} />));
    await userEvent.click(screen.getByRole("button", { name: en.budget.raiseButton }));
    expect(screen.getByRole("dialog", { name: en.budget.raiseTitle })).toBeVisible();
  });
});

describe("RaiseTodayDialog", () => {
  const open = (onRaised = vi.fn()) => {
    render(withIntl(<RaiseTodayDialog effectiveDailyUsd={5} onRaised={onRaised} onOpenChange={vi.fn()} />));
    return onRaised;
  };
  const field = () => screen.getByRole("textbox", { name: en.budget.raiseLabel });
  const confirm = () => screen.getByRole("button", { name: en.budget.raiseConfirm });

  it("requires more than the effective cap: the minimum is the cap plus one cent", async () => {
    raiseToday.mockClear();
    open();
    await userEvent.clear(field());
    await userEvent.type(field(), "5");
    expect(screen.getByText("Enter at least $5.01.")).toBeVisible();
    expect(confirm()).toBeDisabled();
    await userEvent.clear(field());
    await userEvent.type(field(), "5.01");
    expect(confirm()).toBeEnabled();
    expect(raiseToday).not.toHaveBeenCalled();
  });

  it("raises today's cap, then calls onRaised so the composer can send again", async () => {
    const order: string[] = [];
    raiseToday.mockImplementation(async () => {
      order.push("raise");
      return { ...status, todayOverrideUsd: 9, effectiveDailyUsd: 9 };
    });
    const onRaised = vi.fn(() => order.push("raised"));
    open(onRaised);
    await userEvent.clear(field());
    await userEvent.type(field(), "9");
    await userEvent.click(confirm());
    expect(raiseToday).toHaveBeenCalledExactlyOnceWith(9, "en");
    await vi.waitFor(() => expect(onRaised).toHaveBeenCalledOnce());
    expect(order).toEqual(["raise", "raised"]);
    expect(notify.success).toHaveBeenCalled();
  });

  it("keeps the dialog open and reports a refused raise", async () => {
    raiseToday.mockRejectedValue(
      new ApiError(ErrorCode.VALIDATION_FAILED, "x", 400, {
        fields: [{ field: "dailyUsd", code: "INVALID" }],
      }),
    );
    const onRaised = open();
    await userEvent.click(confirm());
    await vi.waitFor(() => expect(notify.error).toHaveBeenCalled());
    expect(onRaised).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeVisible();
    expect(screen.getByText(en.budget.errors.serverRejected)).toBeVisible();
    await userEvent.type(field(), "7");
    expect(screen.queryByText(en.budget.errors.serverRejected)).toBeNull();
  });
});

describe("budgetRefusalOf", () => {
  it("reads spent, limit and reset time from BUDGET_DAILY_EXCEEDED details", () => {
    const err = new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, details, "req_1");
    expect(budgetRefusalOf(err)).toEqual(details);
  });

  it("ignores other errors and malformed details", () => {
    expect(budgetRefusalOf(undefined)).toBeUndefined();
    expect(budgetRefusalOf(new ApiError(ErrorCode.RUN_ALREADY_ACTIVE, "x", 409, details))).toBeUndefined();
    expect(
      budgetRefusalOf(new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, { spentUsd: "5" })),
    ).toBeUndefined();
  });

  it("rejects non-finite or negative amounts and invalid reset timestamps", () => {
    for (const invalid of [
      { ...details, spentUsd: Infinity },
      { ...details, spentUsd: -1 },
      { ...details, limitUsd: Infinity },
      { ...details, limitUsd: -1 },
      { ...details, resetsAt: "not-a-date" },
    ]) {
      expect(
        budgetRefusalOf(new ApiError(ErrorCode.BUDGET_DAILY_EXCEEDED, "x", 402, invalid)),
      ).toBeUndefined();
    }
  });
});
