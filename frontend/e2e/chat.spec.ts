import { expect, test, type Page } from "@playwright/test";

import { RUN_TIMEOUT, signIn } from "./helpers";

/**
 * Drives the whole agent loop over the real UI Message Stream: stations stream in, the risky tool waits
 * for approval, the run folds into its summary, and a citation opens its source block.
 * Requires a core (or the fake core in `mock-core/`) that serves the chat stream.
 */
test("streams a run, waits for approval, then cites its evidence", async ({ page }, testInfo) => {
  await signIn(page);
  await expect(page.getByRole("heading", { level: 2, name: "Hôm nay bạn cần tra gì?" })).toBeVisible();
  await expect(page.getByRole("list", { name: "Nguồn công cụ" })).toBeVisible();
  await page.getByLabel("Tin nhắn").fill("Chính sách hoàn tiền 2026 thay đổi gì?");
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
  const approval = page.getByRole("region", { name: "Cần bạn duyệt" });
  await expect(approval).toBeVisible({ timeout: RUN_TIMEOUT });
  await approval.getByRole("button", { name: "Cho phép", exact: true }).click();

  await expect(page.getByRole("button", { name: /Đã suy nghĩ · 3 lần gọi công cụ/ })).toBeVisible({
    timeout: RUN_TIMEOUT,
  });
  await page
    .getByRole("button", { name: /^Nguồn 1: / })
    .first()
    .click();
  // A touch press shows the source in a sheet first; its button opens it in Evidence.
  if (testInfo.project.name === "mobile")
    await page.getByRole("button", { name: "Mở trong Bằng chứng" }).click();
  // From xl the evidence is a docked column (complementary); below it a modal sheet.
  const evidence = page.getByRole(testInfo.project.name === "mobile" ? "dialog" : "complementary", {
    name: "Bằng chứng",
  });
  await expect(evidence.getByRole("heading", { name: "chinh-sach-hoan-tien-2026.pdf" })).toBeVisible();
  await expect(evidence.getByText(/14 \(mười bốn\) ngày/)).toBeVisible();
  await expect(evidence.locator('[data-hit="true"]').first()).toContainText(/14 \(mười bốn\) ngày/);
  await evidence.getByRole("button", { name: "Nguồn 3" }).first().click();
  await expect(evidence.locator('[data-hit="true"]').first()).toContainText(/Chứng từ hợp lệ/);
  await expect(evidence.locator('[aria-busy="true"]')).toHaveCount(0);
});

test("opens a stored conversation from recents", async ({ page }, testInfo) => {
  await signIn(page);
  if (testInfo.project.name === "mobile") await page.getByRole("button", { name: "Mở menu" }).click();
  const conversation = page.getByRole("link", { name: "Chính sách hoàn tiền 2026", exact: true });
  const recents = page.locator('ul:has(a[href^="/chat/"])');
  // Earlier chat specs can push the seeded conversation beyond the first page.
  await expect
    .poll(async () => {
      if (await conversation.count()) return true;
      await recents.locator("li").last().scrollIntoViewIfNeeded();
      return false;
    })
    .toBe(true);
  await conversation.click();
  await expect(page.getByRole("heading", { level: 1, name: "Chính sách hoàn tiền 2026" })).toBeVisible();
  await expect(page.getByRole("table")).toContainText("14 ngày");
});

test("Stop answers NOT_FOUND for another org's run and an unknown run", async ({ page }, testInfo) => {
  await signIn(page);
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const headers = { "X-CSRF-Token": csrf, "Content-Type": "application/json" };
  const orgId = ((await (await page.request.get("/api/v1/orgs")).json()).data as { id: string }[])[0]?.id;
  expect(orgId).toBeTruthy();
  const agentId = (
    (await (await page.request.get(`/api/v1/orgs/${orgId}/agents`)).json()).data as { id: string }[]
  )[0]?.id;
  expect(agentId).toBeTruthy();
  const runId = `R-stop-scope-${testInfo.project.name}-${Date.now()}`;
  const chat = await page.request.post(`/api/v1/orgs/${orgId}/chat`, {
    headers,
    data: {
      id: `chat-stop-scope-${testInfo.project.name}-${Date.now()}`,
      agentId,
      trigger: "submit-message",
      message: {
        id: `msg-${Date.now()}`,
        role: "user",
        parts: [{ type: "text", text: "Test Stop" }],
        metadata: { runId },
      },
    },
  });
  expect(chat.status()).toBe(200);
  const created = await page.request.post("/api/v1/orgs", {
    headers,
    data: { name: `Stop scope ${testInfo.project.name}-${Date.now()}`, externalParsing: false },
  });
  expect(created.status()).toBe(201);
  const foreignOrgId = (await created.json()).data.id as string;

  const foreign = await page.request.post(`/api/v1/orgs/${foreignOrgId}/runs/${runId}/stop`, { headers });
  expect(foreign.status()).toBe(404);
  expect((await foreign.json()).error.code).toBe("NOT_FOUND");
  const unknown = await page.request.post(`/api/v1/orgs/${orgId}/runs/R-never-started/stop`, { headers });
  expect(unknown.status()).toBe(404);
  expect((await unknown.json()).error.code).toBe("NOT_FOUND");
  const own = await page.request.post(`/api/v1/orgs/${orgId}/runs/${runId}/stop`, { headers });
  expect(own.status()).toBe(202);
  // The scripted run parks on its approval sign; Stop cancels a parked run and closes its approvals (R4).
  expect((await own.json()).data.status).toBe("cancelled");
});

/** The composer's text field, whose label is the same while a run streams. */
const field = (page: Page) => page.getByLabel("Tin nhắn");

async function ask(page: Page, text: string) {
  await signIn(page);
  await field(page).fill(text);
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/chat\/[\w-]+$/);
}

test("steers a running run and shows the note on its line", async ({ page }) => {
  await ask(page, "Chính sách hoàn tiền 2026 thay đổi gì?");
  // The run id arrives with the first chunk; until then the steer button stays disabled.
  const steer = page.getByRole("button", { name: "Gửi chỉ dẫn" });
  await expect(page.getByRole("button", { name: "Dừng", exact: true })).toBeVisible();
  await field(page).fill("Chỉ cần bảng giá");
  await expect(steer).toBeEnabled({ timeout: RUN_TIMEOUT });
  await steer.click();
  await expect(page.getByText("Bạn đã nhắc: Chỉ cần bảng giá")).toBeVisible({ timeout: RUN_TIMEOUT });
  await expect(field(page)).toHaveValue("");
  // The run folds only once it finishes, so approve the parked call first. The scripted run makes three tool
  // calls (two KB reads and the approved Linear issue), the same count as the first test.
  const approval = page.getByRole("region", { name: "Cần bạn duyệt" });
  await expect(approval).toBeVisible({ timeout: RUN_TIMEOUT });
  await approval.getByRole("button", { name: "Cho phép", exact: true }).click();
  // The note is part of the folded steps once the answer lands.
  await page.getByRole("button", { name: /Đã suy nghĩ · 3 lần gọi công cụ/ }).click({ timeout: RUN_TIMEOUT });
  await expect(page.getByText("Bạn đã nhắc: Chỉ cần bảng giá")).toBeVisible();
});

test("folds live steps behind Details and drops thinking when approval pauses the run", async ({ page }) => {
  await ask(page, "Test live steps");
  const details = page.getByRole("button", { name: /^Chi tiết/ }).first();
  await expect(details).toBeVisible({ timeout: RUN_TIMEOUT });
  await expect(details).toHaveAttribute("aria-expanded", "false");
  const trail = page.locator(`[id="${await details.getAttribute("aria-controls")}"]`);
  // FB-3b shows only the newest station or thinking row until the owner expands the trail.
  await expect(trail.locator("ol > li")).toHaveCount(1);
  await details.click();
  const expanded = page.getByRole("button", { name: /^Ẩn chi tiết/ }).first();
  await expect(expanded).toHaveAttribute("aria-expanded", "true");
  await expect(trail.locator("ol > li").nth(1)).toBeVisible();
  await expanded.click();
  await expect(details).toHaveAttribute("aria-expanded", "false");
  await expect(trail.locator("ol > li")).toHaveCount(1);
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  await expect(page.getByRole("status").filter({ hasText: "Đang suy nghĩ…" })).toHaveCount(0);
});

test("steer to a finished run is refused with RUN_NOT_ACTIVE", async ({ page }) => {
  await signIn(page);
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const headers = { "X-CSRF-Token": csrf, "Content-Type": "application/json" };
  const orgId = ((await (await page.request.get("/api/v1/orgs")).json()).data as { id: string }[])[0]?.id;
  const res = await page.request.post(`/api/v1/orgs/${orgId}/runs/R-never-started/steer`, {
    headers,
    data: { text: "hello" },
  });
  expect(res.status()).toBe(409);
  expect((await res.json()).error.code).toBe("RUN_NOT_ACTIVE");
});

test("Stop ends the run, keeps the partial answer and offers to retry", async ({ page }) => {
  await ask(page, "Chính sách hoàn tiền 2026 thay đổi gì?");
  const stop = page.getByRole("button", { name: "Dừng", exact: true });
  await expect(stop).toBeVisible();
  const stopped = page.waitForResponse(
    (res) => /\/runs\/[^/]+\/stop$/.test(res.url()) && res.status() === 202,
  );
  // Wait for the run id, which the stop endpoint needs, then stop mid-run.
  await field(page).fill("x");
  await expect(page.getByRole("button", { name: "Gửi chỉ dẫn" })).toBeEnabled({ timeout: RUN_TIMEOUT });
  await stop.click();
  await stopped;
  const notice = page.getByRole("status").filter({ hasText: "Câu trả lời bị dừng giữa chừng" });
  await expect(notice).toBeVisible();
  await expect(notice.getByText(/^req_/)).toBeVisible();
  await expect(notice.getByRole("button", { name: "Thử lại" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Gửi", exact: true })).toBeVisible();
});

const STORED_CHAT_TEST_TIMEOUT_MS = 60_000;

test("a stored conversation rings the flagged citation and counts it", async ({ page }, testInfo) => {
  // Several stopped chats can sit above the finished one, and each costs a navigation.
  test.setTimeout(STORED_CHAT_TEST_TIMEOUT_MS);
  await signIn(page);
  const openMenu = async () => {
    if (testInfo.project.name === "mobile") await page.getByRole("button", { name: "Mở menu" }).click();
  };
  await openMenu();
  // Earlier tests leave stopped and parked chats at the top of the list; open the first that finished its citations.
  const chats = page.getByRole("link", { name: /^Chính sách hoàn tiền 2026/ });
  const flagged = page
    .getByRole("button", { name: /^Nguồn 3: .*Trích dẫn này có thể không khớp nguồn/ })
    .first();
  await expect(chats.first()).toBeVisible();
  // On a phone the drawer unmounts its list once a link is taken, so count the chats before the first click.
  const total = await chats.count();
  for (let i = 0; i < total && !(await flagged.isVisible()); i++) {
    if (i > 0) await openMenu();
    await chats.nth(i).click();
    await flagged.waitFor({ timeout: 2000 }).catch(() => undefined);
  }
  await expect(flagged).toBeVisible();
  await expect(page.getByRole("button", { name: /^Nguồn 1: / }).first()).toBeVisible();
  await expect(page.getByText("1 trích dẫn có thể không khớp nguồn")).toBeVisible();
});

test("a compacted run says how many earlier turns were summarized", async ({ page }) => {
  await ask(page, "[mock:compact] Chính sách hoàn tiền 2026?");
  await expect(page.getByText("Đã tóm tắt 6 lượt trước để giữ ngữ cảnh gọn.")).toBeVisible({
    timeout: RUN_TIMEOUT,
  });
});

test("a streamed error shows its catalog message, the request id and a retry", async ({ page }) => {
  await ask(page, "[mock:error] Chính sách hoàn tiền 2026?");
  const alert = page.getByRole("alert").filter({ hasText: "Lượt trả lời quá thời gian cho phép." });
  await expect(alert.first()).toBeVisible({ timeout: RUN_TIMEOUT });
  await expect(alert.first().getByText(/^req_/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Thử lại" })).toBeVisible();
});

/** The question runs until the scripted Linear call waits for the owner; returns the sign. */
async function askUntilPending(page: Page) {
  await ask(page, "Chính sách hoàn tiền 2026 thay đổi gì?");
  const sign = page.getByRole("region", { name: "Cần bạn duyệt" });
  await expect(sign).toBeVisible({ timeout: RUN_TIMEOUT });
  return sign;
}

test.describe("approval states", () => {
  test("approve continues the answer in the same assistant bubble", async ({ page }) => {
    const sign = await askUntilPending(page);
    await expect(page.locator("article")).toHaveCount(1);
    await sign.getByRole("button", { name: "Cho phép", exact: true }).click();
    // The sign gives way to the tool's result inside the one assistant message.
    await expect(page.getByText(/Đã tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
    await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toHaveCount(0);
    await expect(page.locator("article")).toHaveCount(1);
    await expect(page.locator("article").getByRole("link", { name: /Linear/ })).toBeVisible();
    // Nothing is parked any more: no hint over the composer, and the thread offers no error notice.
    await expect(page.getByText("Gửi tin mới sẽ huỷ yêu cầu duyệt.")).toHaveCount(0);
  });

  test("deny shows the station as denied and the answer acknowledges it", async ({ page }) => {
    const sign = await askUntilPending(page);
    await sign.getByRole("button", { name: "Từ chối", exact: true }).click();
    await expect(page.getByText(/Mình đã bỏ qua bước tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
    await expect(page.getByRole("region", { name: "Đã từ chối" }).getByText("Đã từ chối")).toBeVisible();
    await expect(page.getByRole("button", { name: "Cho phép", exact: true })).toHaveCount(0);
  });

  test("reload while pending keeps the sign, the hint and a working approve", async ({ page }) => {
    await askUntilPending(page);
    // The sign is server-rendered, so a click right after reload can land before React hydrates and be lost. The
    // attachment list is read by an effect, so its response marks a hydrated page.
    const hydrated = page.waitForResponse((res) => /\/attachments\?limit=/.test(res.url()));
    await page.reload();
    await hydrated;
    const sign = page.getByRole("region", { name: "Cần bạn duyệt" });
    await expect(sign).toBeVisible();
    await expect(page.getByText("Gửi tin mới sẽ huỷ yêu cầu duyệt.")).toBeVisible();
    // A parked run is not a failure: no retry, no error notice.
    await expect(page.getByRole("button", { name: "Thử lại" })).toHaveCount(0);
    await expect(page.getByLabel("Tin nhắn")).toBeEnabled();
    await sign.getByRole("button", { name: "Cho phép", exact: true }).click();
    await expect(page.getByText(/Đã tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
  });

  test("a new message while pending replaces the old sign", async ({ page }) => {
    await askUntilPending(page);
    await field(page).fill("Thôi, không cần nữa.");
    await page.keyboard.press("Enter");
    await expect(
      page.getByRole("region", { name: "Đã thay bằng tin nhắn mới" }).getByText("Đã thay bằng tin nhắn mới"),
    ).toBeVisible({ timeout: RUN_TIMEOUT });
    // Stored the same way: after a reload the first sign is still closed, never clickable again.
    await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
    await page.reload();
    await expect(page.getByText("Đã thay bằng tin nhắn mới")).toBeVisible();
    await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toHaveCount(1);
  });

  test("approving in a second tab after the first answered toasts the closed approval and reloads the sign", async ({
    page,
    context,
  }) => {
    const sign = await askUntilPending(page);
    const second = await context.newPage();
    await second.goto(page.url());
    await expect(second.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible();
    await sign.getByRole("button", { name: "Cho phép", exact: true }).click();
    await expect(page.getByText(/Đã tạo issue/)).toBeVisible({ timeout: RUN_TIMEOUT });
    await second
      .getByRole("region", { name: "Cần bạn duyệt" })
      .getByRole("button", { name: "Cho phép", exact: true })
      .click();
    // The toast says why in the catalog's words and carries the request id to quote; the sign is replaced by the
    // stored answer, and no failure notice with a retry is left behind.
    const toast = second
      .locator("[data-sonner-toast]")
      .filter({ hasText: "Yêu cầu duyệt đã được xử lý hoặc đã hết hạn." });
    await expect(toast).toBeVisible();
    await expect(toast.getByText(/^req_/)).toBeVisible();
    await expect(second.getByRole("button", { name: "Thử lại" })).toHaveCount(0);
    await expect(second.getByRole("region", { name: "Cần bạn duyệt" })).toHaveCount(0);
    await expect(second.getByText(/Đã tạo issue/)).toBeVisible();
  });
});
