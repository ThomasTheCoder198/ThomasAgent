import { act, render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import en from "@/messages/en.json";
import viMessages from "@/messages/vi.json";
import { ToolWidget } from "./ToolWidget";
import { parseWidget } from "./schema";
import { ChatOrgContext } from "../ChatOrgContext";
import { listComposioAccounts } from "@/features/tools/composio/api";

vi.mock("@/features/tools/composio/api", () => ({ listComposioAccounts: vi.fn() }));
const accounts = vi.mocked(listComposioAccounts);
let intersect: (visible: boolean) => void;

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
      <ChatOrgContext value="org-a">
        <ToolWidget widget={widget} />
      </ChatOrgContext>
    </NextIntlClientProvider>,
  );
}
describe("connect widget", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
    accounts.mockReset().mockResolvedValue([]);
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(callback: IntersectionObserverCallback) {
          intersect = (visible) =>
            callback(
              [{ isIntersecting: visible } as IntersectionObserverEntry],
              this as unknown as IntersectionObserver,
            );
        }
        observe() {
          intersect(true);
        }
        disconnect() {}
      },
    );
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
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
  it.each(["en", "vi"])("checks an expired stored widget once and shows connected (%s)", async (locale) => {
    accounts.mockResolvedValue([{ toolkit: "github", status: "ACTIVE", createdAt: "" }]);
    show({ expiresAt: NOW.toISOString(), locale });
    await act(async () => {});
    expect(screen.getByRole("status")).toHaveTextContent(
      locale === "vi" ? "Đã kết nối github" : "github connected",
    );
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    await act(async () => vi.advanceTimersByTime(15_000));
    expect(accounts).toHaveBeenCalledExactlyOnceWith("org-a", locale);
  });
  it("polls until the matching toolkit is ACTIVE, then hides the action and stops checking", async () => {
    accounts.mockResolvedValueOnce([
      { toolkit: "github", status: "INITIATED", createdAt: "" },
      { toolkit: "slack", status: "ACTIVE", createdAt: "" },
    ]);
    show();
    await act(async () => {});
    expect(screen.getByRole("link")).toBeVisible();
    accounts.mockResolvedValue([{ toolkit: "github", status: "ACTIVE", createdAt: "" }]);
    await act(async () => vi.advanceTimersByTime(5_000));
    expect(screen.getByRole("status")).toHaveTextContent("github connected");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    await act(async () => vi.advanceTimersByTime(15_000));
    act(() => window.dispatchEvent(new Event("focus")));
    expect(accounts).toHaveBeenCalledTimes(2);
  });
  it("rechecks on focus and visible-tab return, pauses offscreen and hidden, and cleans up", async () => {
    const { unmount } = show();
    await act(async () => {});
    await act(async () => window.dispatchEvent(new Event("focus")));
    expect(accounts).toHaveBeenCalledTimes(2);
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    await act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
      vi.advanceTimersByTime(10_000);
      window.dispatchEvent(new Event("focus"));
    });
    expect(accounts).toHaveBeenCalledTimes(2);
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
    await act(async () => document.dispatchEvent(new Event("visibilitychange")));
    expect(accounts).toHaveBeenCalledTimes(3);
    act(() => intersect(false));
    await act(async () => {
      vi.advanceTimersByTime(10_000);
      window.dispatchEvent(new Event("focus"));
    });
    expect(accounts).toHaveBeenCalledTimes(3);
    await act(async () => intersect(true));
    expect(accounts).toHaveBeenCalledTimes(4);
    unmount();
    await act(async () => {
      vi.advanceTimersByTime(10_000);
      window.dispatchEvent(new Event("focus"));
    });
    expect(accounts).toHaveBeenCalledTimes(4);
    expect(vi.getTimerCount()).toBe(0);
  });
  it("recovers from read failures without overlapping requests and stops at expiry", async () => {
    let resolve!: (value: Awaited<ReturnType<typeof listComposioAccounts>>) => void;
    accounts.mockImplementationOnce(
      () =>
        new Promise((done) => {
          resolve = done;
        }),
    );
    show({ expiresAt: "2026-11-03T10:00:12Z" });
    await act(async () => {
      window.dispatchEvent(new Event("focus"));
      vi.advanceTimersByTime(5_000);
    });
    expect(accounts).toHaveBeenCalledTimes(1);
    await act(async () => resolve([]));
    accounts.mockRejectedValueOnce(new Error("offline"));
    await act(async () => vi.advanceTimersByTime(5_000));
    expect(screen.getByRole("link")).toBeVisible();
    await act(async () => vi.advanceTimersByTime(10_000));
    expect(accounts).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button")).toBeDisabled();
  });
  it("ignores a stale account response after the conversation org changes", async () => {
    let resolve!: (value: Awaited<ReturnType<typeof listComposioAccounts>>) => void;
    accounts.mockImplementationOnce(
      () =>
        new Promise((done) => {
          resolve = done;
        }),
    );
    const widget = parseWidget({
      type: "connect",
      toolkit: "github",
      url: "https://connect.composio.dev/demo",
      expiresAt: "2026-11-03T10:01:01Z",
    });
    if (!widget) throw new Error("Invalid fixture");
    const view = (orgId: string) => (
      <NextIntlClientProvider locale="en" messages={en}>
        <ChatOrgContext value={orgId}>
          <ToolWidget widget={widget} />
        </ChatOrgContext>
      </NextIntlClientProvider>
    );
    const { rerender, unmount } = render(view("org-a"));
    rerender(view("org-b"));
    await act(async () => resolve([{ toolkit: "github", status: "ACTIVE", createdAt: "" }]));
    expect(screen.getByRole("link", { name: "Connect github" })).toBeVisible();
    expect(accounts).toHaveBeenNthCalledWith(2, "org-b", "en");
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
