import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, describe, expect, it, vi } from "vitest";

import en from "@/messages/en.json";
import vi_ from "@/messages/vi.json";

import { OfflineNotice } from "./OfflineNotice";

function renderIn(locale: "vi" | "en", onRetry = vi.fn()) {
  render(
    <NextIntlClientProvider locale={locale} messages={locale === "vi" ? vi_ : en}>
      <OfflineNotice onRetry={onRetry} />
    </NextIntlClientProvider>,
  );
  return onRetry;
}

afterEach(() => vi.restoreAllMocks());

describe("OfflineNotice", () => {
  it("says the device is offline and retries the page on demand", async () => {
    const onRetry = renderIn("en");
    expect(screen.getByRole("heading", { name: en.offline.title })).toBeInTheDocument();
    expect(screen.getByText(en.offline.body)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: en.offline.retry }));
    expect(onRetry).toHaveBeenCalledOnce();
  });

  it("speaks Vietnamese by default", () => {
    renderIn("vi");
    expect(screen.getByRole("heading", { name: vi_.offline.title })).toBeInTheDocument();
  });

  it("uses theme tokens only, so light and dark both read", () => {
    renderIn("en");
    const body = screen.getByText(en.offline.body);
    expect(body.className).toContain("text-muted-foreground");
    expect(document.body.innerHTML).not.toMatch(/#[0-9a-f]{3,6}\b/i);
  });

  it("retries by itself when the connection comes back", () => {
    const onRetry = renderIn("en");
    window.dispatchEvent(new Event("online"));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});
