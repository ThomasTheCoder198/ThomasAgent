import { expect, test, type Page } from "@playwright/test";

import { realEnv, REAL_RUN_TIMEOUT, signIn } from "./helpers";

// A test waits for a whole real run (up to the run deadline) plus the steps around it; the 30 s default is for mocks.
const REAL_TEST_TIMEOUT = REAL_RUN_TIMEOUT * 2;

test.describe.configure({ mode: "serial", timeout: REAL_TEST_TIMEOUT });

/** Visiting an org page makes it the current org (proxy.ts sets the cookie). */
async function visitOrg(page: Page, orgId: string) {
  await page.goto(`/orgs/${encodeURIComponent(orgId)}/knowledge-bases`);
}

const agentName = `e2e-${Date.now()}`;
const agentNamePattern = new RegExp(agentName);
const stoppedNotice = "Câu trả lời bị dừng giữa chừng";
const PICKER_MOUNT_TIMEOUT = 10_000;
const LIST_LOAD_TIMEOUT = 10_000;
let conversationUrl = "";
let agentRemoved = false;

/**
 * Deletes the e2e Agent (its conversations go with it). Returns false when it is not in the list, so the same walk
 * serves the last test and the after-all safety net.
 */
async function removeAgent(page: Page): Promise<boolean> {
  await visitOrg(page, realEnv.orgId);
  await page.goto("/agents");
  const link = page.getByRole("link", { name: agentNamePattern });
  // The list loads after the page does; count() does not wait, so give our Agent time to show before concluding it is gone.
  await link
    .first()
    .waitFor({ timeout: LIST_LOAD_TIMEOUT })
    .catch(() => undefined);
  if ((await link.count()) === 0) return false;
  await link.click();
  await page.getByRole("button", { name: "Xoá agent" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Xoá" }).click();
  await expect(page).toHaveURL(/\/agents$/);
  agentRemoved = true;
  return true;
}

// Serial mode skips every test after a failure, including the delete one; this still removes what the run created.
test.afterAll(async ({ browser }, testInfo) => {
  if (!realEnv.orgId || agentRemoved) return;
  const { baseURL, locale } = testInfo.project.use;
  const context = await browser.newContext({ baseURL, locale });
  try {
    const page = await context.newPage();
    await signIn(page);
    await removeAgent(page);
  } finally {
    await context.close();
  }
});

test("@real creates an agent on the org's KB", async ({ page }) => {
  test.skip(!realEnv.orgId, "E2E_ORG_ID is not set");
  await signIn(page, "/agents");
  await visitOrg(page, realEnv.orgId);
  await page.goto("/agents");
  await page.getByRole("button", { name: "Tạo agent" }).click();
  await page.getByRole("dialog").getByRole("textbox", { name: "Tên" }).fill(agentName);
  await page.getByRole("dialog").getByRole("button", { name: "Tạo", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1, name: agentName })).toBeVisible();
});

test("@real asks, streams stations, cites, and opens the cited block", async ({ page }) => {
  test.skip(!realEnv.orgId, "E2E_ORG_ID is not set");
  test.skip(!realEnv.question, "E2E_QUESTION is not set");
  await signIn(page);
  await visitOrg(page, realEnv.orgId);
  await page.goto("/chat");
  // A new chat starts on the org's first Agent, so the chip names that one, not ours. With a single Agent there is
  // no picker and the chip is a plain label.
  const picker = page.getByRole("button", { name: /^Agent(:|$)/ });
  // The Agents load after the page does; isVisible() does not wait, so give the picker time to mount first.
  await picker.waitFor({ timeout: PICKER_MOUNT_TIMEOUT }).catch(() => undefined);
  if (await picker.isVisible()) {
    await picker.click();
    await page.getByRole("menuitemradio", { name: agentNamePattern }).click();
    await expect(picker).toHaveAccessibleName(agentNamePattern);
  }
  await page.getByLabel("Tin nhắn").fill(realEnv.question);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
  conversationUrl = page.url();
  await expect(page.getByText(/Tìm trong KB/).first()).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
  await expect(page.getByRole("button", { name: /(Đã suy nghĩ · )?\d+ lần gọi công cụ/ })).toBeVisible({
    timeout: REAL_RUN_TIMEOUT,
  });
  // The roundels replace the plain [n.m] markers once the citation check has ended, a moment after the steps fold.
  const roundel = page.getByRole("button", { name: /^Nguồn \d+/ }).first();
  await expect(roundel).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
  await roundel.click();
  // Docked panel from 1280px wide, a sheet below it (desktop and mobile projects differ).
  const evidence = page
    .getByRole("complementary", { name: "Bằng chứng" })
    .or(page.getByRole("dialog", { name: "Bằng chứng" }));
  await expect(evidence.locator("[data-hit='true']").first()).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
});

test("@real reopening the conversation renders the stored run the same way", async ({ page }) => {
  test.skip(!conversationUrl, "no conversation from the previous test");
  await signIn(page);
  await visitOrg(page, realEnv.orgId);
  await page.goto(conversationUrl);
  await expect(page.getByRole("button", { name: /(Đã suy nghĩ · )?\d+ lần gọi công cụ/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^Nguồn \d+/ }).first()).toBeVisible();
});

test("@real stop mid-run keeps what streamed", async ({ page }) => {
  test.skip(!conversationUrl, "no conversation from the previous test");
  await signIn(page);
  await visitOrg(page, realEnv.orgId);
  await page.goto(conversationUrl);
  await page
    .getByLabel("Tin nhắn")
    .fill(`${realEnv.question} Giải thích thật chi tiết từng điều khoản và nêu tất cả các mốc thời gian.`);
  await page.keyboard.press("Enter");
  const stop = page.getByRole("button", { name: "Dừng" });
  await expect(stop).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
  await expect(page.getByText(/Tìm trong KB/).last()).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
  await stop.click();
  const notice = page.getByRole("status").filter({ hasText: stoppedNotice });
  await expect(notice.getByRole("button", { name: "Thử lại" })).toBeVisible();
  await page.reload();
  await expect(
    page.getByText("Giải thích thật chi tiết từng điều khoản và nêu tất cả các mốc thời gian."),
  ).toBeVisible();
  // Core settles the cancelled run a moment after Stop; the thread polls until it reads `cancelled`.
  await expect(notice.getByRole("button", { name: "Thử lại" })).toBeVisible({ timeout: REAL_RUN_TIMEOUT });
});

test("@real steer reaches the running run", async ({ page }) => {
  test.skip(!conversationUrl, "no conversation from the previous test");
  await signIn(page);
  await visitOrg(page, realEnv.orgId);
  await page.goto(conversationUrl);
  await page
    .getByLabel("Tin nhắn")
    .fill(`${realEnv.question} So sánh mọi điểm khác biệt, giải thích từng trường hợp và dẫn nguồn.`);
  await page.keyboard.press("Enter");
  // The steer button needs text and the run id; type first, then wait for it to enable.
  await page.getByLabel("Tin nhắn").fill("Trả lời trong đúng một câu.");
  await expect(page.getByRole("button", { name: "Gửi chỉ dẫn" })).toBeEnabled({ timeout: REAL_RUN_TIMEOUT });
  await page.keyboard.press("Enter");
  await expect(page.getByText("Bạn đã nhắc: Trả lời trong đúng một câu.")).toBeVisible({
    timeout: REAL_RUN_TIMEOUT,
  });
  // Let the run end before the Agent (and its runs) is deleted.
  await expect(page.getByRole("button", { name: "Dừng" })).toBeHidden({ timeout: REAL_RUN_TIMEOUT });
});

test("@real a conversation of another org is not found", async ({ page }) => {
  test.skip(!realEnv.secondOrgId || !conversationUrl, "E2E_SECOND_ORG_ID or conversation is not set");
  await signIn(page);
  await visitOrg(page, realEnv.secondOrgId);
  await page.goto(conversationUrl);
  await expect(page.getByRole("heading", { name: "Không tìm thấy trang" })).toBeVisible();
});

test("@real deletes the e2e agent", async ({ page }) => {
  test.skip(!realEnv.orgId, "E2E_ORG_ID is not set");
  await signIn(page);
  expect(await removeAgent(page)).toBe(true);
});
