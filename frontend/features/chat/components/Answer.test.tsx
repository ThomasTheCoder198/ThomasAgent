import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { Answer } from "./Answer";

const renderAnswer = (text: string, onCite: (n: number, block?: number) => void) =>
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Answer text={text} streaming={false} citationNumbers={[1, 2]} flagged={new Set()} onCite={onCite} />
    </NextIntlClientProvider>,
  );

describe("Answer citations", () => {
  it("passes block k of an [n.k] marker to onCite", async () => {
    const onCite = vi.fn();
    renderAnswer("Refund in 14 days [1.2].", onCite);
    await userEvent.click(screen.getByRole("button", { name: /Source 1/ }));
    expect(onCite).toHaveBeenCalledWith(1, 2);
  });

  it("passes no block for a plain [n] marker", async () => {
    const onCite = vi.fn();
    renderAnswer("Refund in 14 days [2].", onCite);
    await userEvent.click(screen.getByRole("button", { name: /Source 2/ }));
    expect(onCite).toHaveBeenCalledWith(2, undefined);
  });

  it("draws a label-style marker after its sentence", () => {
    const { container } = renderAnswer("**[1]** – Refund in 14 days.", vi.fn());
    const group = container.querySelector("span.whitespace-nowrap");
    expect(group?.textContent).toBe("days.1");
    expect(container.textContent?.startsWith("Refund")).toBe(true);
  });
});
