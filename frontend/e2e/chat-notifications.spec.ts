import { expect, test } from "@playwright/test";
import { mkdir } from "node:fs/promises";
import path from "node:path";

import { signIn } from "./helpers";

test("background tool failures stay inline, recover, and leave action errors dismissible", async ({
  page,
}, testInfo) => {
  let failing = true;
  let requests = 0;
  await page.route("**/agents/*/tool-sources", async (route) => {
    requests++;
    if (!failing) return route.continue();
    return route.fulfill({
      status: 400,
      json: {
        error: {
          code: "MCP_DESTINATION_REJECTED",
          message: "The MCP server's address is not allowed.",
          requestId: "req_fb12-background",
        },
      },
    });
  });
  await signIn(page);
  const inline = page.getByRole("status").filter({ hasText: "req_fb12-background" });
  const toasts = page.locator("[data-sonner-toast]");
  await expect(inline).toBeVisible();
  await expect(toasts).toHaveCount(0);
  const initialRequests = requests;
  await page.evaluate(() => {
    window.dispatchEvent(new Event("focus"));
    document.dispatchEvent(new Event("visibilitychange"));
  });
  await expect.poll(() => requests).toBeGreaterThan(initialRequests);
  await expect(inline).toBeVisible();
  await expect(toasts).toHaveCount(0);

  const output = process.env.FB12_SCREENSHOT_DIR;
  if (output) {
    await mkdir(output, { recursive: true });
    const width = testInfo.project.name === "mobile" ? 390 : 1280;
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
      await expect(inline).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({ path: path.join(output, `inline-${width}-${theme}.png`) });
    }
  }

  failing = false;
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(inline).toHaveCount(0);
  await expect(toasts).toHaveCount(0);
  await page.route("**/chat", (route) =>
    route.request().method() === "POST"
      ? route.fulfill({
          status: 503,
          json: { error: { code: "INTERNAL_ERROR", message: "x", requestId: "req_fb12-action" } },
        })
      : route.continue(),
  );
  await page.getByLabel("Tin nhắn").fill("FB12 action failure");
  await page.getByRole("button", { name: "Gửi", exact: true }).click();
  const actionToast = toasts.filter({ hasText: "req_fb12-action" });
  await expect(actionToast).toBeVisible();
  await expect(actionToast.getByRole("button")).toBeVisible();
  await page.mouse.move(0, 0);
  await expect(actionToast).toHaveCount(0, { timeout: 12_000 });
});
