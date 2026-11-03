import { act, render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import en from "@/messages/en.json";
import viMessages from "@/messages/vi.json";
import { ToolWidget } from "./ToolWidget";
import { parseWidget } from "./schema";

const NOW = new Date("2026-11-03T10:00:00Z");
function show({
  expiresAt = "2026-11-03T10:01:01Z",
  url = "https://connect.composio.dev/demo",
  toolkit = "github",
  locale = "en",
} = {}) {
  const widget = parseWidget({ type: "connect", toolkit, url, expiresAt });
  if (!widget) throw new Error("Invalid connect fixture");
  return render(
    <NextIntlClientProvider locale={locale} messages={locale === "vi" ? viMessages : en}>
      <ToolWidget widget={widget} />
    </NextIntlClientProvider>,
  );
}
describe("connect widget", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
  });
  afterEach(() => vi.useRealTimers());
  it("names a safe new-tab action and its countdown accessibly", () => {
    show();
    const link = screen.getByRole("link", { name: "Connect github" });
    expect(link).toHaveAttribute("href", "https://connect.composio.dev/demo");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noopener noreferrer nofollow");
    expect(link).toHaveAccessibleDescription("Link expires in 1:01");
    expect(screen.getByRole("timer")).toHaveTextContent("1:01");
    act(() => vi.advanceTimersByTime(1000));
    expect(screen.getByRole("timer")).toHaveTextContent("1:00");
  });
  it("removes the capability and disables the action exactly at expiry", () => {
    const interval = vi.spyOn(window, "setInterval");
    const clear = vi.spyOn(window, "clearInterval");
    show({ expiresAt: "2026-11-03T10:00:01Z" });
    const timer = interval.mock.results.at(-1)?.value;
    act(() => vi.advanceTimersByTime(1000));
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Connect github" })).toBeDisabled();
    expect(screen.getByRole("button")).toHaveAccessibleDescription("Link expired — ask again for a new link");
    expect(screen.getByRole("status")).toHaveTextContent("Link expired — ask again for a new link");
    expect(clear).toHaveBeenCalledWith(timer);
  });
  it("renders persisted expired links disabled in Vietnamese", () => {
    show({ expiresAt: NOW.toISOString(), locale: "vi" });
    expect(screen.getByRole("button", { name: "Kết nối github" })).toBeDisabled();
    expect(screen.getByText("Liên kết đã hết hạn — hỏi lại để lấy liên kết mới")).toBeVisible();
  });
  it("drops unsafe URLs and escapes toolkit HTML", () => {
    const { container } = show({ url: "javascript:alert(1)", toolkit: "<script>bad</script>" });
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Connect <script>bad</script>" })).toBeDisabled();
    expect(container.querySelector("script,iframe")).toBeNull();
  });
  it("cleans up the countdown when unmounted", () => {
    const { unmount } = show();
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
