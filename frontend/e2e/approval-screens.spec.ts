import { expect, test, type Page } from "@playwright/test";

import { RUN_TIMEOUT, signIn } from "./helpers";

/**
 * M3a 3a.5-4 review captures of the chat approval states against the fake core (on demand: `SCREENS=1`, see
 * `playwright.config.ts`): each state at 390, 768 and 1280 px in both themes. The expired and interrupted states have
 * no trigger in the fake core; the unit tests cover them.
 */
const OUT = "../docs/superpowers/reports";
const WIDTHS = [390, 768, 1280] as const;
const THEMES = ["light", "dark"] as const;
const HEIGHT = 900;
const SETTLE_MS = 600;

test.use({ reducedMotion: "reduce" });

async function theme(page: Page, value: (typeof THEMES)[number]) {
  await page.evaluate((t) => {
    localStorage.setItem("theme", t);
    document.documentElement.setAttribute("data-theme", t);
  }, value);
}

/** The state on screen, captured at every width in both themes (a resize keeps the conversation as it is). */
async function shootAll(page: Page, state: string) {
  // The Next dev indicator is not part of the product UI.
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  for (const mode of THEMES) {
    await theme(page, mode);
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: HEIGHT });
      await page.waitForTimeout(SETTLE_MS);
      await page.screenshot({ path: `${OUT}/m3a-chat-approval-${state}-${width}-${mode}.png` });
    }
  }
}

async function pending(page: Page) {
  await signIn(page);
  await page.getByLabel("Tin nhắn").fill("Chính sách hoàn tiền 2026 thay đổi gì?");
  await page.keyboard.press("Enter");
  const sign = page.getByRole("region", { name: "Cần bạn duyệt" });
  await expect(sign).toBeVisible({ timeout: RUN_TIMEOUT });
  return sign;
}

test("@screens approval states", async ({ page }) => {
  test.setTimeout(360_000);
  await page.setViewportSize({ width: 1280, height: HEIGHT });

  const sign = await pending(page);
  await shootAll(page, "pending");
  await sign.getByRole("button", { name: "Cho phép", exact: true }).click();
  await expect(page.getByText(/Đã tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
  await shootAll(page, "approved");

  const denySign = await pending(page);
  await denySign.getByRole("button", { name: "Từ chối", exact: true }).click();
  await expect(page.getByText(/Mình đã bỏ qua bước tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
  await shootAll(page, "denied");

  await pending(page);
  await page.getByLabel("Tin nhắn").fill("Thôi, không cần nữa.");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Đã thay bằng tin nhắn mới" })).toBeVisible({
    timeout: RUN_TIMEOUT,
  });
  await shootAll(page, "superseded");

  await pending(page);
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const orgId = ((await (await page.request.get("/api/v1/orgs")).json()).data as { id: string }[])[0]?.id;
  const chatId = new URL(page.url()).pathname.split("/").at(-1);
  const detail = await page.request.get(`/api/v1/orgs/${orgId}/conversations/${chatId}`);
  const runId = ((await detail.json()).data as { lastRun: { id: string } }).lastRun.id;
  const stopped = await page.request.post(`/api/v1/orgs/${orgId}/runs/${runId}/stop`, {
    headers: { "X-CSRF-Token": csrf },
  });
  expect(stopped.status()).toBe(202);
  await page.reload();
  await expect(page.getByRole("region", { name: "Đã dừng" })).toBeVisible();
  await shootAll(page, "stopped");
});
