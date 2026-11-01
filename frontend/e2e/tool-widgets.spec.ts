import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

for (const theme of ["light", "dark"] as const) {
  test(`declarative widgets, fallback and safe content (${theme})`, async ({ page }, info) => {
    test.setTimeout(120_000);
    const width = info.project.name === "mobile" ? 390 : 1280;
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
    const errors: string[] = [];
    const failedRequests: string[] = [];
    const chatStatuses: number[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (message) => {
      if (["error", "warning"].includes(message.type())) errors.push(message.text());
    });
    page.on("response", (response) => {
      if (response.url().includes("/api/") && response.status() >= 400)
        failedRequests.push(`${response.status()} ${response.url()}`);
      if (response.url().endsWith("/chat") && response.request().method() === "POST")
        chatStatuses.push(response.status());
    });
    await page.route("https://example.com/widget.png", (route) =>
      route.fulfill({
        contentType: "image/svg+xml",
        body: '<svg xmlns="http://www.w3.org/2000/svg" width="80" height="80"><rect width="80" height="80" fill="#E4D8C2"/></svg>',
      }),
    );
    await signIn(page);
    const chatResponse = page.waitForResponse(
      (response) => response.url().endsWith("/chat") && response.request().method() === "POST",
    );
    await page.getByLabel("Tin nhắn", { exact: true }).fill("[mock:widgets]");
    await page.keyboard.press("Enter");
    await (await chatResponse).finished();
    await expect(page.getByText("Đã hiển thị kết quả công cụ.", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Gửi", exact: true })).toBeVisible();
    // A completed run collapses its stations; expand to read the retained tool results.
    const table = page.getByRole("region", { name: "Bảng kết quả công cụ" });
    const summary = page.getByRole("button", { name: /8 công cụ/ });
    await summary.click();
    await expect(summary).toHaveAttribute("aria-expanded", "true");
    await expect(table).toBeVisible();
    await expect(table.getByRole("row")).toHaveCount(201);
    await expect(page.getByText("+3 dòng khác", { exact: true })).toBeVisible();
    await table.focus();
    await page.keyboard.press("ArrowDown");
    await expect(table).toBeFocused();
    await expect(page.getByText("<script>alert('widget')</script>", { exact: true })).toBeVisible();
    await expect(page.getByRole("link", { name: "Tài liệu hướng dẫn" })).toHaveAttribute(
      "rel",
      "noopener noreferrer nofollow",
    );
    await expect(page.getByRole("link", { name: "bao-cao.csv" })).toHaveAttribute(
      "href",
      "https://example.com/report.csv",
    );
    await expect(page.getByRole("img", { name: "Tài liệu hướng dẫn" })).toHaveAttribute(
      "referrerpolicy",
      "no-referrer",
    );
    await expect(page.locator('a[href^="javascript:"], img[src^="data:"], iframe')).toHaveCount(0);
    await expect(page.getByText("Kiểu mới: kết quả tóm tắt")).toBeVisible();
    await expect(page.getByText("Dữ liệu lỗi: kết quả tóm tắt")).toBeVisible();
    await expect(page.getByText("Connect đang chờ chủ sở hữu")).toBeVisible();
    for (const details of await page.locator("details").all()) {
      await details.locator("summary").click();
      await expect(details.getByRole("table", { name: "Dữ liệu biểu đồ" })).toBeVisible();
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    // User scrolling releases the chat's follow-to-bottom behavior before visual inspection.
    await page.mouse.move(width / 2, 300);
    await page.mouse.wheel(0, -10_000);
    await table.scrollIntoViewIfNeeded();
    await expect(table).toBeInViewport();
    await page.screenshot({
      path: `../docs/superpowers/reports/m3b-3b.6-4-${width}-${theme}.png`,
      fullPage: true,
    });
    for (const [index, chart] of (await page.locator("details").all()).entries()) {
      await chart.scrollIntoViewIfNeeded();
      await expect(chart).toBeInViewport();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-4-${width}-${theme}-chart-${index}.png`,
      });
    }
    expect(chatStatuses).toEqual([200]);
    expect(failedRequests).toEqual([]);
    expect(errors).toEqual([]);
  });
}
