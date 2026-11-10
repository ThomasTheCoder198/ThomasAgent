import { expect, test, type Page } from "@playwright/test";

import { RUN_TIMEOUT, signIn } from "./helpers";

/**
 * M4.1: Settings → Budget guard, the daily-cap notice with "Nâng trần hôm nay", the run-cap notice and the Usage page,
 * against the fake core (`mock-core/budget.ts`, `usage.ts` and the `[mock:budget-daily]` / `[mock:run-cap]` markers).
 * The budget is one shared state in the fake, so the tests that change it run in order on the desktop project only;
 * the Usage page only reads and runs on both.
 */
const MOCK_CORE_URL = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
const DAILY_LABEL = "Trần mỗi ngày (USD)";
const RUN_LABEL = "Trần mỗi lượt (USD)";
const MS_PER_DAY = 86_400_000;
/** The default preset: today and the 29 days before it. */
const DEFAULT_WINDOW_DAYS_BEFORE_TODAY = 29;
const ISO_DATE_LENGTH = 10;
/** Long enough for a toast to mount if the page were going to raise one. */
const TOAST_SETTLE_MS = 1000;
/** The tooltip must outlive the `pointerleave` that follows a finger lifting. */
const TOUCH_HOLD_MS = 1000;
const BAR = 5;
const NEXT_BAR = 6;

test.describe("budget", () => {
  test.describe.configure({ mode: "serial" });
  test.skip(
    ({ isMobile }) => isMobile,
    "the budget is shared state; the phone layout is checked in the captures",
  );

  test.beforeEach(async ({ request }) => {
    await request.post(`${MOCK_CORE_URL}/__mock/reset?budget=1`);
  });

  test("saves both caps in Settings and keeps them after a reload", async ({ page }) => {
    await signIn(page, "/settings");
    await expect(page.getByRole("heading", { name: "Budget guard" })).toBeVisible();
    await expect(page.getByRole("textbox", { name: DAILY_LABEL })).toHaveValue("5");
    await expect(page.getByRole("textbox", { name: RUN_LABEL })).toHaveValue("0.5");
    await expect(page.getByText(/Hôm nay đã dùng/)).toBeVisible();

    await page.getByRole("textbox", { name: DAILY_LABEL }).fill("6");
    await page.getByRole("textbox", { name: RUN_LABEL }).fill("0,4");
    await page.getByRole("button", { name: /Lưu thay đổi/ }).click();
    await expect(page.getByText("Đã lưu trần chi phí.")).toBeVisible();
    await page.reload();
    await expect(page.getByRole("textbox", { name: DAILY_LABEL })).toHaveValue("6");
    await expect(page.getByRole("textbox", { name: RUN_LABEL })).toHaveValue("0.4");
  });

  test("refuses a zero cap in the field and keeps Save disabled", async ({ page }) => {
    await signIn(page, "/settings");
    await page.getByRole("textbox", { name: DAILY_LABEL }).fill("0");
    await expect(page.getByText("Phải lớn hơn 0.")).toBeVisible();
    await expect(page.getByRole("button", { name: /Lưu thay đổi/ })).toBeDisabled();
  });

  test("core rejects a cap above its configured maximum in the matching field", async ({ page }) => {
    await signIn(page, "/settings");
    await page.getByRole("textbox", { name: DAILY_LABEL }).fill("1001");
    await page.getByRole("button", { name: /L.*thay/ }).click();
    await expect(page.getByRole("textbox", { name: DAILY_LABEL })).toHaveAttribute("aria-invalid", "true");
    await expect(page.getByText(/^Core/)).toBeVisible();
    await expect(page.getByRole("button", { name: /L.*thay/ })).toBeEnabled();
  });

  test("leaving the platform tab with unsaved caps asks first, and discarding restores them", async ({
    page,
  }) => {
    await signIn(page, "/settings");
    await page.getByRole("textbox", { name: DAILY_LABEL }).fill("7");
    await page.getByRole("tab", { name: /Công ty Demo/ }).click();
    await expect(page.getByRole("alertdialog", { name: "Bỏ thay đổi chưa lưu?" })).toBeVisible();
    await page.getByRole("button", { name: "Tiếp tục sửa" }).click();
    await expect(page.getByRole("textbox", { name: DAILY_LABEL })).toHaveValue("7");
    await page.getByRole("tab", { name: /Công ty Demo/ }).click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: /Bỏ thay đổi/ })
      .click();
    await page.getByRole("tab", { name: /Mặc định nền tảng/ }).click();
    await expect(page.getByRole("textbox", { name: DAILY_LABEL })).toHaveValue("5");
  });

  test("a send over the daily cap shows the notice; raising today's cap lets the same draft send", async ({
    page,
  }) => {
    await signIn(page, "/chat");
    const field = page.getByLabel("Tin nhắn");
    const draft = "Chính sách hoàn tiền 2026 [mock:budget-daily]";
    await field.fill(draft);
    await page.keyboard.press("Enter");

    await expect(page.getByText("Đã dùng hết ngân sách hôm nay.")).toBeVisible();
    await expect(page.getByRole("alert").filter({ hasText: "ngân sách hôm nay" })).toContainText(
      /Đã dùng .* \/ .* hôm nay\. Ngân sách đặt lại lúc 00:00 UTC\./,
    );
    // Nothing was stored: the address and the thread are back to the empty chat, and the draft is in the field.
    await expect(page).toHaveURL(/\/chat$/);
    await expect(field).toHaveValue(draft);
    await expect(page.getByRole("button", { name: "Gửi" })).toBeDisabled();

    await page.getByRole("button", { name: "Nâng trần hôm nay" }).click();
    const dialog = page.getByRole("dialog", { name: "Nâng trần hôm nay" });
    await expect(dialog.getByRole("textbox", { name: "Trần mới cho hôm nay (USD)" })).toHaveValue("6");
    await dialog.getByRole("textbox", { name: "Trần mới cho hôm nay (USD)" }).fill("5");
    await expect(dialog.getByText(/Nhập ít nhất/)).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Nâng trần", exact: true })).toBeDisabled();
    await dialog.getByRole("textbox", { name: "Trần mới cho hôm nay (USD)" }).fill("8");
    await dialog.getByRole("button", { name: "Nâng trần", exact: true }).click();

    await expect(page.getByText(/Đã nâng trần hôm nay lên/)).toBeVisible();
    await expect(page.getByText("Đã dùng hết ngân sách hôm nay.")).toHaveCount(0);
    await expect(field).toHaveValue(draft);
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
    await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  });

  test("a refusal inside an existing conversation keeps the thread, restores the draft and raises no toast", async ({
    page,
  }) => {
    await signIn(page, "/chat");
    const field = page.getByLabel("Tin nhắn");
    await field.fill("Chính sách hoàn tiền 2026 thay đổi gì?");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
    const conversationUrl = page.url();
    const approval = page.getByRole("region", { name: "Cần bạn duyệt" });
    await expect(approval).toBeVisible({ timeout: RUN_TIMEOUT });
    await approval.getByRole("button", { name: "Cho phép", exact: true }).click();
    await expect(page.getByRole("button", { name: /Đã suy nghĩ · 3 lần gọi công cụ/ })).toBeVisible({
      timeout: RUN_TIMEOUT,
    });
    const toasts = page.locator("[data-sonner-toast]");
    const toastsBefore = await toasts.count();

    const draft = "Còn trường hợp nào ngoại lệ? [mock:budget-daily]";
    await field.fill(draft);
    await page.keyboard.press("Enter");

    await expect(page.getByText("Đã dùng hết ngân sách hôm nay.")).toBeVisible();
    // Core stored nothing for the refused send: same address, the earlier exchange stays, the refused text is gone
    // from the thread and back in the field.
    await expect(page).toHaveURL(conversationUrl);
    await expect(page.locator("p", { hasText: "Chính sách hoàn tiền 2026 thay đổi gì?" })).toBeVisible();
    await expect(page.locator("p", { hasText: "Còn trường hợp nào ngoại lệ?" })).toHaveCount(0);
    await expect(field).toHaveValue(draft);
    await expect(page.getByRole("alert").filter({ hasText: "ngân sách hôm nay" })).toHaveCount(1);
    // The notice is the whole answer: a toast on top of it would say the same thing twice.
    await page.waitForTimeout(TOAST_SETTLE_MS);
    await expect(toasts).toHaveCount(toastsBefore);
    await expect(toasts.filter({ hasText: /ngân sách/ })).toHaveCount(0);

    await page.getByRole("button", { name: "Nâng trần hôm nay" }).click();
    const dialog = page.getByRole("dialog", { name: "Nâng trần hôm nay" });
    await dialog.getByRole("textbox", { name: "Trần mới cho hôm nay (USD)" }).fill("8");
    await dialog.getByRole("button", { name: "Nâng trần", exact: true }).click();
    await expect(page.getByText("Đã dùng hết ngân sách hôm nay.")).toHaveCount(0);
    await expect(field).toHaveValue(draft);
    await expect(page).toHaveURL(conversationUrl);
  });

  test("a run stopped at its cost cap says so, with the cap, Retry and a link to Budget guard", async ({
    page,
  }) => {
    await signIn(page, "/chat");
    await page.getByLabel("Tin nhắn").fill("Chính sách hoàn tiền 2026 [mock:run-cap]");
    await page.keyboard.press("Enter");
    const notice = page
      .getByRole("alert")
      .filter({ hasText: "Lượt này đã dừng vì chạm trần chi phí mỗi lượt" });
    await expect(notice).toContainText("(", { timeout: RUN_TIMEOUT });
    await expect(notice).toContainText(/\$0\.50|0,50/);
    // What streamed before the stop is kept: the KB search and its sources, with no answer text, and no live row.
    await expect(page.getByText(/Tìm trong KB/)).toBeVisible();
    await expect(page.getByText("5 đoạn từ 2 tài liệu")).toBeVisible();
    await expect(page.getByText("Đang suy nghĩ")).toHaveCount(0);
    const retry = page.waitForRequest(
      (req) =>
        req.method() === "POST" &&
        /\/chat$/.test(req.url()) &&
        req.postData()?.includes("regenerate-message") === true,
    );
    await page.getByRole("button", { name: "Thử lại" }).first().click();
    await retry;
    await expect(notice).toBeVisible({ timeout: RUN_TIMEOUT });
    await page.getByRole("link", { name: "Mở Budget guard" }).click();
    await expect(page).toHaveURL(/\/settings#budget-guard$/);
    // The page scrolls inside its own container: the anchor must still bring the row into view.
    await expect(page.getByRole("heading", { name: "Budget guard" })).toBeInViewport();
  });
});

test.describe("usage", () => {
  const dateOf = (ms: number) => new Date(ms).toISOString().slice(0, ISO_DATE_LENGTH);

  test("shows totals, the chart's table and the unknown-cost caveat for the default 30 days", async ({
    page,
  }) => {
    await signIn(page, "/usage");
    await expect(page.getByRole("heading", { level: 1, name: "Chi phí model" })).toBeVisible();
    await expect(page.getByRole("radio", { name: "30 ngày" })).toBeChecked();
    await expect(page.getByText(/lượt gọi chưa rõ chi phí nên chưa nằm trong tổng/)).toBeVisible();
    const models = page.getByRole("table", { name: "Theo model" });
    await expect(models.getByText("anthropic/claude-sonnet-5.5")).toBeVisible();
    await expect(models.getByText("chưa rõ chi phí")).toBeVisible();
    await expect(page.getByRole("table", { name: "Chi phí theo ngày (bảng)" })).toBeAttached();
    await expect(page.getByRole("table", { name: "Theo vai trò" })).toBeVisible();
    await expect(page.getByRole("table", { name: "Tỷ lệ lỗi công cụ" })).toBeVisible();
  });

  test("the total on the page is the total the API returns for the same range", async ({ page }) => {
    await signIn(page, "/usage");
    const to = dateOf(Date.now() + MS_PER_DAY);
    const from = dateOf(Date.now() - DEFAULT_WINDOW_DAYS_BEFORE_TODAY * MS_PER_DAY);
    const res = await page.request.get(`/api/v1/usage?from=${from}T00:00:00Z&to=${to}T00:00:00Z`);
    const total = ((await res.json()) as { data: { totalCostUsd: number } }).data.totalCostUsd;
    const expected = new Intl.NumberFormat("vi-VN", {
      style: "currency",
      currency: "USD",
      minimumFractionDigits: 2,
      maximumFractionDigits: 4,
    }).format(total);
    await expect(page.getByRole("term").filter({ hasText: "Tổng chi phí" })).toBeVisible();
    await expect(page.locator("dd").first()).toContainText(expected);
  });

  test("moves the range and the org filter through the URL", async ({ page }) => {
    await signIn(page, "/usage");
    await page.getByRole("radio", { name: "7 ngày" }).click();
    await expect(page).toHaveURL(/\/usage\?from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}$/);
    await expect(page.getByRole("radio", { name: "7 ngày" })).toBeChecked();
    // The org filter is a searchable dropdown (FB-14): open it, pick the org, and the trigger names the choice.
    await page.getByRole("button", { name: /^Phạm vi:/ }).click();
    await page.getByRole("option", { name: /Công ty Demo/ }).click();
    await expect(page).toHaveURL(/orgId=/);
    await expect(page.getByRole("button", { name: /^Phạm vi: .*Công ty Demo/ })).toBeVisible();
    await page.getByRole("radio", { name: "Tháng này" }).click();
    await expect(page.getByRole("radio", { name: "Tháng này" })).toBeChecked();
    await expect(page).toHaveURL(/orgId=/);
  });

  test("a range core refuses shows core's message with the presets still usable", async ({ page }) => {
    await signIn(page, "/usage");
    await page.goto("/usage?from=2026-01-01&to=2026-10-01");
    await expect(page.getByText("Dữ liệu gửi lên không hợp lệ.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Thử lại" })).toHaveCount(0);
    await page.getByRole("radio", { name: "30 ngày" }).click();
    await expect(page.getByRole("radio", { name: "30 ngày" })).toBeChecked();
    await expect(page.getByRole("heading", { level: 2, name: "Chi phí theo ngày" })).toBeVisible();
  });
});

test.describe("usage chart tooltip", () => {
  const tooltip = (page: Page) => page.locator('[data-slot="usage-tooltip"]');
  const bar = (page: Page, index: number) => page.locator('svg rect[fill="transparent"]').nth(index);

  test.describe("with a mouse", () => {
    test.skip(({ isMobile }) => isMobile, "hover needs a pointer that can hover");

    test("shows on hover and leaves with the pointer", async ({ page }) => {
      await signIn(page, "/usage");
      await bar(page, BAR).hover();
      await expect(tooltip(page)).toHaveCount(1);
      await page.getByRole("heading", { level: 1 }).hover();
      await expect(tooltip(page)).toHaveCount(0);
    });
  });

  test.describe("with a finger", () => {
    test.use({ hasTouch: true });

    test("a tap keeps the tooltip, a second tap or a tap outside or Escape clears it", async ({ page }) => {
      await signIn(page, "/usage");
      await bar(page, BAR).tap();
      await expect(tooltip(page)).toHaveCount(1);
      // `pointerleave` fires as the finger lifts; the tooltip must survive it.
      await page.waitForTimeout(TOUCH_HOLD_MS);
      await expect(tooltip(page)).toHaveCount(1);

      await bar(page, NEXT_BAR).tap();
      await expect(tooltip(page)).toHaveCount(1);
      await page.waitForTimeout(TOUCH_HOLD_MS);
      await expect(tooltip(page)).toHaveCount(1);

      await bar(page, NEXT_BAR).tap();
      await expect(tooltip(page)).toHaveCount(0);

      await bar(page, BAR).tap();
      await expect(tooltip(page)).toHaveCount(1);
      await page.getByRole("heading", { level: 1 }).tap();
      await expect(tooltip(page)).toHaveCount(0);

      await bar(page, BAR).tap();
      await expect(tooltip(page)).toHaveCount(1);
      await page.keyboard.press("Escape");
      await expect(tooltip(page)).toHaveCount(0);
    });
  });
});

/** A fresh page can show the old and the new composer for a moment while the route fades; wait for the one. */
async function ask(page: Page, question: string) {
  const field = page.getByLabel("Tin nhắn");
  // The count can change between the check and the fill while the route fades, so they retry together.
  await expect(async () => {
    await expect(field).toHaveCount(1);
    await field.fill(question);
  }).toPass();
}

/** Review captures for the impeccable finish (excluded from the default run by `grepInvert`). */
const OUT = "../docs/superpowers/reports";
const VIEWPORTS = {
  "1440x900": { width: 1440, height: 900 },
  "390x844": { width: 390, height: 844 },
} as const;
const SETTLE_MS = 600;

async function theme(page: Page, value: "light" | "dark") {
  await page.evaluate((t) => {
    localStorage.setItem("theme", t);
    document.documentElement.setAttribute("data-theme", t);
  }, value);
}

async function shot(page: Page, name: string, size: string, mode: string) {
  // The Next dev indicator is not part of the product UI.
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  await page.waitForTimeout(SETTLE_MS);
  await page.screenshot({ path: `${OUT}/m4-4.1-6-mock-${name}-${size}-${mode}.png` });
}

test.describe("captures", () => {
  test.use({ reducedMotion: "reduce" });
  test.skip(({ isMobile }) => isMobile, "captures set their own viewports");

  test("@screens budget and usage surfaces", async ({ page, request }) => {
    test.setTimeout(240_000);
    for (const [size, viewport] of Object.entries(VIEWPORTS)) {
      for (const mode of ["light", "dark"] as const) {
        await request.post(`${MOCK_CORE_URL}/__mock/reset?budget=1`);
        await page.setViewportSize(viewport);
        await signIn(page, "/usage");
        await theme(page, mode);
        await expect(page.getByRole("heading", { level: 1, name: "Chi phí model" })).toBeVisible();
        await shot(page, "usage", size, mode);

        await page.goto("/settings#budget-guard");
        await theme(page, mode);
        const heading = page.getByRole("heading", { name: "Budget guard" });
        await expect(heading).toBeVisible();
        await heading.evaluate((el) => el.scrollIntoView({ block: "start" }));
        await page.getByRole("textbox", { name: DAILY_LABEL }).fill("6");
        await page.getByRole("textbox", { name: RUN_LABEL }).fill("0");
        await shot(page, "settings-budget", size, mode);

        await page.goto("/chat");
        await theme(page, mode);
        await ask(page, "Chính sách hoàn tiền 2026 [mock:budget-daily]");
        await page.keyboard.press("Enter");
        await expect(page.getByText("Đã dùng hết ngân sách hôm nay.")).toBeVisible();
        await shot(page, "budget-notice", size, mode);
        await page.getByRole("button", { name: "Nâng trần hôm nay" }).click();
        await expect(page.getByRole("dialog", { name: "Nâng trần hôm nay" })).toBeVisible();
        await shot(page, "raise-dialog", size, mode);

        await request.post(`${MOCK_CORE_URL}/__mock/reset?budget=1`);
        await page.goto("/chat");
        await theme(page, mode);
        await ask(page, "Chính sách hoàn tiền 2026 [mock:run-cap]");
        await page.keyboard.press("Enter");
        await expect(page.getByRole("link", { name: "Mở Budget guard" })).toBeVisible({
          timeout: RUN_TIMEOUT,
        });
        await shot(page, "run-cap-notice", size, mode);
      }
    }
  });
});
