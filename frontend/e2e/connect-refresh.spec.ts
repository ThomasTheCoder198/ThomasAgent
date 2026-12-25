import { expect, test } from "@playwright/test";
import { apiSession, signIn } from "./helpers";

const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";

for (const theme of ["light", "dark"] as const) {
  test(`connect widget refresh and stored conversation (${theme})`, async ({ page, request }, info) => {
    test.setTimeout(120_000);
    const width = info.project.name === "mobile" ? 390 : 1280;
    await page.setViewportSize({ width, height: 900 });
    await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
    const errors: string[] = [],
      failures: string[] = [];
    let accountReads = 0,
      sends = 0;
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (message) => {
      if (["error", "warning"].includes(message.type())) errors.push(message.text());
    });
    page.on("response", (response) => {
      if (response.url().includes("/api/") && response.status() >= 400)
        failures.push(`${response.status()} ${response.url()}`);
      if (response.url().endsWith("/composio/accounts")) accountReads++;
      if (response.url().endsWith("/chat") && response.request().method() === "POST") sends++;
    });
    await signIn(page);
    const { headers } = await apiSession(page);
    const created = await page.request.post("/api/v1/orgs", {
      headers,
      data: { name: `Connect ${info.project.name} ${theme} ${Date.now()}`, externalParsing: false },
    });
    expect(created.ok()).toBe(true);
    const orgId = (await created.json()).data.id as string;
    const seed = (status: string) =>
      request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}&status=${status}`);
    await seed("pending");
    await page.context().addCookies([{ name: "thomas_org", value: orgId, url: page.url() }]);
    try {
      await page.goto("/chat");
      // By role, not by label: a page still streaming in holds a hidden copy of the composer for a moment.
      await page.getByRole("textbox", { name: "Tin nhắn", exact: true }).fill("[mock:connect-refresh]");
      await page.keyboard.press("Enter");
      await expect(page.getByText("Kết nối tài khoản để tiếp tục.", { exact: true })).toBeVisible();
      const summary = page.getByRole("button", { name: /3 lần gọi công cụ/ });
      await summary.click();
      const link = page.getByRole("link", { name: "Kết nối github", exact: true });
      await link.scrollIntoViewIfNeeded();
      await expect(link).toBeVisible();
      await expect(page.getByText("Công cụ Composio báo lỗi.", { exact: true })).toBeVisible();
      await expect(page.getByText("Công cụ MCP báo lỗi.", { exact: true })).toBeVisible();
      await expect.poll(() => accountReads).toBeGreaterThan(0);
      await page.screenshot({ path: info.outputPath(`d3f3-${width}-${theme}-pending.png`) });
      await page.context().route("https://connect.composio.dev/mock-github", (route) =>
        route.fulfill({
          contentType: "text/html",
          body: '<button type="button">Complete connection</button>',
        }),
      );
      const popupReady = page.waitForEvent("popup");
      await link.click();
      const popup = await popupReady;
      await popup.getByRole("button", { name: "Complete connection" }).click();
      expect((await seed("active")).ok()).toBe(true);
      await popup.close();
      await page.bringToFront();
      const connected = page.getByRole("status").filter({ hasText: "Đã kết nối github" });
      await expect(connected).toBeVisible();
      await expect(link).toHaveCount(0);
      expect(sends).toBe(1);
      await page.screenshot({ path: info.outputPath(`d3f3-${width}-${theme}-connected.png`) });
      const stoppedReads = accountReads;
      await page.waitForTimeout(5_500);
      expect(accountReads).toBe(stoppedReads);
      await page.reload();
      await summary.click();
      await expect(connected).toBeVisible();
      await expect(link).toHaveCount(0);
      await expect(page.getByText("Công cụ Composio báo lỗi.", { exact: true })).toBeVisible();
      expect(sends).toBe(1);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      expect(errors).toEqual([]);
      expect(failures).toEqual([]);
    } finally {
      await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}`);
    }
  });
}
