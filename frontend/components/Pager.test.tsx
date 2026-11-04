import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it, vi } from "vitest";

import messages from "@/messages/en.json";

import { Pager, pagerKeyHandler } from "./Pager";

function pager(props: Partial<Parameters<typeof Pager>[0]> = {}) {
  const handlers = { onPrev: vi.fn(), onNext: vi.fn() };
  render(
    <NextIntlClientProvider locale="en" messages={messages}>
      <Pager page={2} canPrev canNext {...handlers} {...props} />
    </NextIntlClientProvider>,
  );
  return handlers;
}

describe("Pager", () => {
  it("names the buttons and the page, and calls the handlers", async () => {
    const { onPrev, onNext } = pager();
    expect(screen.getByText("Page 2")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Previous page" }));
    await userEvent.click(screen.getByRole("button", { name: "Next page" }));
    expect(onPrev).toHaveBeenCalledOnce();
    expect(onNext).toHaveBeenCalledOnce();
  });

  it("disables the ends and everything while loading", () => {
    pager({ page: 1, canPrev: false });
    expect(screen.getByRole("button", { name: "Previous page" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Next page" })).toBeEnabled();
  });

  it("is hidden when there is a single page", () => {
    pager({ page: 1, canPrev: false, canNext: false });
    expect(screen.queryByRole("navigation")).toBeNull();
  });

  it("disables both buttons while loading", () => {
    pager({ loading: true });
    expect(screen.getByRole("button", { name: "Next page" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Previous page" })).toBeDisabled();
  });

  it("flips pages with the arrow keys, except while typing in a field", () => {
    const handlers = { canPrev: true, canNext: true, onPrev: vi.fn(), onNext: vi.fn() };
    render(
      <div onKeyDown={pagerKeyHandler(handlers)}>
        <button>row</button>
        <input aria-label="q" />
      </div>,
    );
    fireEvent.keyDown(screen.getByRole("button"), { key: "ArrowRight" });
    fireEvent.keyDown(screen.getByRole("button"), { key: "ArrowLeft" });
    fireEvent.keyDown(screen.getByLabelText("q"), { key: "ArrowRight" });
    expect(handlers.onNext).toHaveBeenCalledOnce();
    expect(handlers.onPrev).toHaveBeenCalledOnce();
  });
});
