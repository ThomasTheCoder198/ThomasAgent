import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import type { Citation } from "../run-view";
import { Answer } from "./Answer";

const cite = (
  n: number,
  section: string[],
  extra: Partial<NonNullable<Citation["locator"]>> = {},
): Citation => ({
  n,
  sourceId: `S${n}`,
  title: section.at(-1) ?? "",
  fileName: "Quy chế nhân sự.pdf",
  locator: {
    fileId: "f",
    kbId: "k",
    fileName: "Quy chế nhân sự.pdf",
    kbName: "kb",
    section,
    pageStart: 3,
    pageEnd: 3,
    blockIds: [],
    score: 0.9,
    locators: [],
    ...extra,
  },
});

const leave = cite(1, ["Nghỉ phép năm"]);
const leaveAgain = cite(2, ["Nghỉ phép năm"]);
const overtime = cite(3, ["Làm thêm giờ"]);

type Extra = { flagged?: number[]; selected?: number; citations?: Citation[] };

const renderAnswer = (text: string, onCite: (n: number, block?: number) => void, extra: Extra = {}) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Answer
        text={text}
        streaming={false}
        citations={extra.citations ?? [leave, leaveAgain, overtime]}
        flagged={new Set(extra.flagged)}
        selected={extra.selected}
        onCite={onCite}
      />
    </NextIntlClientProvider>,
  );

describe("Answer citations", () => {
  it("names the section on the pill and passes block k of an [n.k] marker to onCite", async () => {
    const onCite = vi.fn();
    renderAnswer("Refund in 14 days [1.2].", onCite);
    const pill = screen.getByRole("button", { name: /Source 1/ });
    expect(pill).toHaveTextContent("Nghỉ phép năm");
    expect(pill).toHaveAttribute(
      "aria-label",
      expect.stringContaining("Quy chế nhân sự.pdf › Nghỉ phép năm"),
    );
    await userEvent.click(pill);
    expect(onCite).toHaveBeenCalledWith(1, 2);
  });

  it("passes no block for a plain [n] marker", async () => {
    const onCite = vi.fn();
    renderAnswer("Refund in 14 days [3].", onCite);
    await userEvent.click(screen.getByRole("button", { name: /Source 3/ }));
    expect(onCite).toHaveBeenCalledWith(3, undefined);
  });

  it("collapses a repeated section in one cluster into one ×N pill and keeps distinct sections apart", async () => {
    const onCite = vi.fn();
    renderAnswer("Leave is 12 days.[1][2][3]", onCite);
    const pills = screen.getAllByRole("button");
    expect(pills).toHaveLength(2);
    expect(pills[0]).toHaveTextContent("Nghỉ phép năm×2");
    expect(pills[0]).toHaveAttribute("aria-label", expect.stringContaining("2 citations of this section"));
    expect(pills[1]).toHaveTextContent("Làm thêm giờ");
    await userEvent.click(pills[0]!);
    expect(onCite).toHaveBeenCalledWith(1, undefined);
  });

  it("does not collapse the same section across separate sentences", () => {
    renderAnswer("One.[1] Two.[2]", vi.fn());
    expect(screen.getAllByRole("button")).toHaveLength(2);
  });

  it("falls back to the file name without extension when the source has no section", () => {
    renderAnswer("Policy.[1]", vi.fn(), { citations: [cite(1, [])] });
    expect(screen.getByRole("button", { name: /Source 1/ })).toHaveTextContent("Quy chế nhân sự");
  });

  it("flags a doubted claim with a trailing ! and the warning in the label", () => {
    renderAnswer("Overtime.[3]", vi.fn(), { flagged: [3] });
    const pill = screen.getByRole("button", { name: /Source 3/ });
    expect(pill).toHaveTextContent("Làm thêm giờ!");
    expect(pill).toHaveAttribute("aria-label", expect.stringContaining("may not match its source"));
  });

  it("marks the selected source's pill pressed, including a collapsed one", () => {
    renderAnswer("Leave.[1][2]", vi.fn(), { selected: 2 });
    expect(screen.getByRole("button")).toHaveAttribute("aria-pressed", "true");
  });

  it("selects from the keyboard with Enter and Space", async () => {
    const onCite = vi.fn();
    renderAnswer("Leave.[1]", onCite);
    await userEvent.tab();
    expect(screen.getByRole("button")).toHaveFocus();
    await userEvent.keyboard("{Enter}");
    await userEvent.keyboard(" ");
    expect(onCite).toHaveBeenCalledTimes(2);
  });

  it("opens the preview card on focus with file › section and the passage, and closes it on Escape", async () => {
    renderAnswer("Leave.[1]", vi.fn(), {
      citations: [cite(1, ["Nghỉ phép năm"], { snippet: "12 ngày nghỉ phép năm" })],
    });
    await userEvent.tab();
    expect(await screen.findByText("12 ngày nghỉ phép năm")).toBeVisible();
    expect(screen.getAllByText("Quy chế nhân sự.pdf › Nghỉ phép năm").length).toBeGreaterThan(0);
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByText("12 ngày nghỉ phép năm")).not.toBeInTheDocument();
  });

  it("draws a pill after its sentence in a no-wrap group", () => {
    const { container } = renderAnswer("**[1]** – Refund in 14 days.", vi.fn());
    const group = container.querySelector("span.whitespace-nowrap");
    expect(group?.textContent).toBe("days.Nghỉ phép năm");
    expect(container.textContent?.startsWith("Refund")).toBe(true);
  });
});
