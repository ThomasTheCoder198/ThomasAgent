import { expect, test, type Page } from "@playwright/test";

import { capturePage, realEnv, REAL_RUN_TIMEOUT, RUN_TIMEOUT, signIn } from "./helpers";

/** Review captures for the impeccable finish (excluded from the default run by `grepInvert`). */
const out = "../.impeccable/review";
const desktop = { width: 1440, height: 900 };
const mobile = { width: 390, height: 844 };
const wide = { width: 1920, height: 1080 };
const SETTLE_MS = 600;

// Stills cannot show motion; reduced motion makes every capture deterministic and exercises that path too.
test.use({ reducedMotion: "reduce" });

async function theme(page: Page, value: "light" | "dark") {
  await page.evaluate((t) => {
    localStorage.setItem("theme", t);
    document.documentElement.setAttribute("data-theme", t);
  }, value);
}

async function shot(page: Page, name: string) {
  // The Next dev indicator is not part of the product UI.
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  await page.waitForTimeout(SETTLE_MS);
  await capturePage(page, { path: `${out}/${name}.png` });
}

async function openAgent(page: Page, name: string, tab: string) {
  await page.goto("/agents");
  await page.getByRole("link", { name: new RegExp(name) }).click();
  if (tab !== "Tổng quan") await page.getByRole("tab", { name: tab, exact: true }).click();
}

test("@screens capture", async ({ page }) => {
  test.skip(!!process.env.REAL_CORE, "the mock capture needs the fake core; the real one is below");
  test.setTimeout(180_000);
  await page.setViewportSize(desktop);
  await page.goto("/login");
  await shot(page, "login-desktop");
  await page.setViewportSize(mobile);
  await shot(page, "login-mobile");

  await page.setViewportSize(desktop);
  await signIn(page);
  await theme(page, "light");
  await shot(page, "m2-chat-empty-agent-picker-desktop-light");
  await shot(page, "chat-new-desktop-light");

  await page
    .getByLabel("Tin nhắn")
    .fill("Chính sách hoàn tiền 2026 thay đổi gì so với bản 2024? Sau đó tạo issue trên Linear.");
  await page.keyboard.press("Enter");
  await expect(page.getByText("Đang suy nghĩ…")).toBeVisible({ timeout: RUN_TIMEOUT });
  await page.screenshot({ path: `${out}/chat-thinking-desktop-light.png` });
  await expect(page.getByText("Tìm trong KB")).toBeVisible({ timeout: RUN_TIMEOUT });
  await page.screenshot({ path: `${out}/chat-streaming-desktop-light.png` });
  const approval = page.getByRole("region", { name: "Cần bạn duyệt" });
  await expect(approval).toBeVisible({ timeout: RUN_TIMEOUT });
  await shot(page, "chat-approval-desktop-light");
  await approval.getByRole("button", { name: "Cho phép", exact: true }).click();

  await expect(page.getByText("Đã tạo issue")).toBeVisible({ timeout: RUN_TIMEOUT });
  await page.getByRole("link", { name: "Chính sách hoàn tiền 2026", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Chính sách hoàn tiền 2026" })).toBeVisible();
  await page.getByRole("button", { name: "Nguồn 1" }).first().click();
  await shot(page, "chat-done-desktop-light");
  await shot(page, "m2-chat-evidence-desktop-light");
  await page.getByRole("button", { name: /Đã suy nghĩ · \d+ lần gọi công cụ/ }).click();
  await shot(page, "chat-done-expanded-desktop-light");
  await page.getByRole("button", { name: /Đã suy nghĩ · \d+ lần gọi công cụ/ }).click();
  await theme(page, "dark");
  await shot(page, "chat-done-desktop-dark");

  await page.setViewportSize(mobile);
  await page.keyboard.press("Escape");
  await shot(page, "chat-done-mobile-dark");
  await page.getByRole("button", { name: "Nguồn 1" }).first().click();
  await shot(page, "evidence-sheet-mobile-dark");
  await page.keyboard.press("Escape");
  await theme(page, "light");
  await page.getByRole("button", { name: "Mở menu" }).click();
  await shot(page, "drawer-mobile-light");

  await page.setViewportSize(desktop);
  // /knowledge-bases redirects to the current org's list.
  await page.goto("/knowledge-bases");
  await expect(page).toHaveURL(/\/orgs\/[^/]+\/knowledge-bases$/);
  await shot(page, "kb-list-desktop-light");

  await page.request.post(`${process.env.MOCK_CORE_URL ?? "http://localhost:8787"}/__mock/reset`);
  await page.goto("/agents");
  await shot(page, "agents-list-desktop-light");
  await page.getByRole("button", { name: "Tạo agent" }).click();
  await shot(page, "m2-agents-create-dialog-desktop-light");
  await page.keyboard.press("Escape");
  await openAgent(page, "Trợ lý pháp chế", "Tổng quan");
  await shot(page, "agent-savebar-hidden-desktop-light");
  await page.getByRole("textbox", { name: "Tên" }).fill(" ");
  await shot(page, "agent-empty-name-desktop-light");
  await page.getByRole("button", { name: "Hoàn tác" }).click();
  await openAgent(page, "CSKH đơn hàng", "Knowledge");
  await shot(page, "agent-knowledge-desktop-light");
  await openAgent(page, "Trợ lý pháp chế", "Tools");
  await shot(page, "agent-tools-desktop-light");
  await theme(page, "dark");
  await openAgent(page, "Trợ lý pháp chế", "Models");
  await shot(page, "agent-models-desktop-dark");
  await theme(page, "light");
  await page.setViewportSize(mobile);
  await openAgent(page, "Trợ lý pháp chế", "Tools");
  await shot(page, "agent-tools-mobile-light");

  await page.setViewportSize(desktop);
  await page.goto("/settings");
  await shot(page, "m2-settings-platform-desktop-light");
  await page.getByRole("tab", { name: /Công ty Demo/ }).click();
  await shot(page, "m2-settings-org-desktop-light");

  await page.setViewportSize(wide);
  await page.goto("/chat/c-hoan-tien-2026");
  await shot(page, "chat-done-wide-light");
  await page.getByRole("button", { name: /Thu gọn sidebar/ }).click();
  await shot(page, "chat-rail-wide-light");
  await page.getByRole("button", { name: /Mở rộng sidebar/ }).click();
});

const FINAL_SHOTS = "../.superpowers/sdd/2026-10-17-m2-agent-chat/2c-6-design-shots";

async function finalShot(page: Page, name: string, themeName: "light" | "dark") {
  await theme(page, themeName);
  await page.waitForTimeout(SETTLE_MS);
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  await page.screenshot({ path: `${FINAL_SHOTS}/${name}-${themeName}.png` });
}

async function finalShotThemes(page: Page, name: string) {
  for (const value of themes) await finalShot(page, name, value);
}

test("@screens captures run notices at explicit viewports", async ({ page }, testInfo) => {
  test.skip(!!process.env.REAL_CORE, "these state captures use mock-core scenarios");
  test.setTimeout(180_000);
  const viewport = testInfo.project.name === "mobile" ? mobile : desktop;
  const size = testInfo.project.name;
  await page.setViewportSize(viewport);
  await signIn(page);

  await page.goto("/chat");
  await expect(page.getByRole("button", { name: /^Agent(:|$)/ })).toBeVisible();
  await finalShotThemes(page, `chat-empty-${size}`);

  await page.getByLabel("Tin nhắn").last().fill("Chính sách hoàn tiền 2026 thay đổi gì?");
  await page.keyboard.press("Enter");
  await expect(page.getByText("Tìm trong KB")).toBeVisible({ timeout: RUN_TIMEOUT });
  await finalShotThemes(page, `chat-streaming-${size}`);
  await page.getByLabel("Tin nhắn").last().fill("Chỉ cần bảng giá");
  await page.getByRole("button", { name: "Gửi chỉ dẫn" }).click();
  await expect(page.getByText("Bạn đã nhắc: Chỉ cần bảng giá")).toBeVisible({ timeout: RUN_TIMEOUT });
  await finalShotThemes(page, `chat-steer-note-${size}`);
  await page.getByRole("button", { name: "Dừng" }).click();
  const stopped = page.getByRole("status").filter({ hasText: "Câu trả lời bị dừng giữa chừng" });
  await expect(stopped).toBeVisible();
  await expect(stopped.getByRole("button", { name: "Thử lại" })).toBeVisible();
  await finalShotThemes(page, `chat-stop-notice-${size}`);

  await page.goto("/chat");
  await page.getByLabel("Tin nhắn").last().fill("[mock:compact] Chính sách hoàn tiền 2026?");
  await page.keyboard.press("Enter");
  await expect(page.getByText(/Đã tóm tắt 6 lượt trước/)).toBeVisible({ timeout: RUN_TIMEOUT });
  await finalShotThemes(page, `chat-compaction-${size}`);

  await page.goto("/chat");
  await page.getByLabel("Tin nhắn").last().fill("[mock:error] Chính sách hoàn tiền 2026?");
  await page.keyboard.press("Enter");
  const error = page.getByRole("alert").filter({ hasText: "Lượt trả lời quá thời gian cho phép." });
  await expect(error.first()).toBeVisible({ timeout: RUN_TIMEOUT });
  await finalShotThemes(page, `chat-stream-error-${size}`);

  await page.goto("/chat/c-hoan-tien-2026");
  await expect(page.getByRole("button", { name: "Nguồn 1" }).first()).toBeVisible();
  await page.getByRole("button", { name: "Nguồn 1" }).first().click();
  await finalShotThemes(page, `chat-evidence-open-${size}`);
  await page.keyboard.press("Escape");

  await page.goto("/agents");
  await finalShotThemes(page, `agents-list-${size}`);
  await page.getByRole("button", { name: "Tạo agent" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await finalShotThemes(page, `agents-create-${size}`);
  await page.keyboard.press("Escape");

  await page.goto("/settings");
  await finalShotThemes(page, `settings-platform-${size}`);
  await page.getByRole("tab", { name: /Công ty Demo/ }).click();
  await finalShotThemes(page, `settings-org-${size}`);
});

/** Milestone captures for `docs/superpowers/reports/m2-<screen>-<viewport>-<theme>.png`, on the real stack. */
const REPORTS = "../docs/superpowers/reports";
const viewports = { desktop, mobile } as const;
const themes = ["light", "dark"] as const;

async function report(page: Page, screen: string, viewport: string, value: string) {
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  await page.waitForTimeout(SETTLE_MS);
  await page.screenshot({ path: `${REPORTS}/m2-${screen}-${viewport}-${value}.png` });
}

/** next-themes reads the stored choice at boot; set it, reload, and check it took before anything is captured. */
async function applyTheme(page: Page, value: string) {
  await theme(page, value as "light" | "dark");
  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", value);
}

async function eachLook(page: Page, run: (viewport: string, value: string) => Promise<void>) {
  for (const [viewport, size] of Object.entries(viewports)) {
    for (const value of themes) {
      await page.setViewportSize(size);
      await run(viewport, value);
    }
  }
}

test("@screens @real M2 captures on the real stack", async ({ page }) => {
  test.setTimeout(900_000);
  test.skip(!realEnv.orgId || !realEnv.question, "E2E_ORG_ID and E2E_QUESTION are not set");
  await page.setViewportSize(desktop);
  await signIn(page);
  await page.goto(`/orgs/${encodeURIComponent(realEnv.orgId)}/knowledge-bases`);

  // The empty chat with the Agent picker (the org has two or more Agents).
  await eachLook(page, async (viewport, value) => {
    await page.goto("/chat");
    await applyTheme(page, value);
    await expect(page.getByRole("button", { name: /^Agent(:|$)/ })).toBeVisible();
    await report(page, "chat-empty", viewport, value);
  });

  // One real run, then the same stored answer in every look with the Evidence Viewer open.
  await page.goto("/chat");
  await page.getByLabel("Tin nhắn").fill(realEnv.question);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
  const conversation = page.url();
  const roundel = page.getByRole("button", { name: /^Nguồn \d+/ }).first();
  await expect(roundel).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
  await expect(page.getByRole("button", { name: "Dừng" })).toBeHidden({ timeout: REAL_RUN_TIMEOUT });
  await eachLook(page, async (viewport, value) => {
    await page.goto(conversation);
    await applyTheme(page, value);
    await page
      .getByRole("button", { name: /^Nguồn \d+/ })
      .first()
      .click();
    await expect(
      page
        .getByRole("complementary", { name: "Bằng chứng" })
        .or(page.getByRole("dialog", { name: "Bằng chứng" }))
        .locator("[data-hit='true']")
        .first(),
    ).toBeVisible({ timeout: 30_000 });
    await report(page, "chat-evidence", viewport, value);
  });

  await eachLook(page, async (viewport, value) => {
    await page.goto("/agents");
    await applyTheme(page, value);
    await page.getByRole("button", { name: "Tạo agent" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
    await report(page, "agents-create", viewport, value);
  });

  await eachLook(page, async (viewport, value) => {
    await page.goto("/settings");
    await applyTheme(page, value);
    await expect(page.getByRole("heading", { level: 1, name: "Cài đặt model" })).toBeVisible();
    await report(page, "settings-platform", viewport, value);
    await page.getByRole("tab", { name: /E2E-M2 org A|Công ty/ }).click();
    await report(page, "settings-org", viewport, value);
  });
});
