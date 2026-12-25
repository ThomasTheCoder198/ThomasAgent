import { expect, test, type Response } from "@playwright/test";

import {
  apiSession,
  chatIdOf,
  Cleanup,
  createTestAgent,
  expectParked,
  pickAgent,
  RUN_TIMEOUT,
  signIn,
  storedRunStatus,
} from "./helpers";

const OUT = "../docs/superpowers/reports";
const HEIGHT = 900;
const SETTLE_MS = 300;

const cleanup = new Cleanup();
test.afterEach(() => cleanup.run());

const isToolSourcesSave = (response: Response) =>
  response.url().includes("/tool-sources") && response.request().method() === "PUT";
const isStop = (response: Response) =>
  response.url().endsWith("/stop") && response.request().method() === "POST";

test("parked Stop closes the approval without navigation and the chip includes App tools", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const width = info.project.name === "mobile" ? 390 : 1280;
  await page.setViewportSize({ width, height: HEIGHT });
  await signIn(page);
  const { headers, orgId } = await apiSession(page);
  // Its own Agent: both projects and agent-tools.spec run at once against one mock core.
  const agent = await createTestAgent(page, cleanup, `stop ${info.project.name}`);
  const endpoint = `/api/v1/orgs/${orgId}/agents/${agent.id}/tool-sources`;
  const baseline = (await (await page.request.get(endpoint)).json()).data;
  const suffix = agent.name.split(" ").at(-1);
  const slug = `stop${info.project.name}${suffix}`;
  const appName = `Stop fixture ${suffix}`;
  const tools = ["first", "second"]
    .map(
      (name) =>
        `  - name: ${name}\n    description: Synthetic tool\n    route: /${name}\n    readOnly: true\n    inputSchema: {type: object, additionalProperties: false}`,
    )
    .join("\n");
  const manifest = `schemaVersion: 1\nid: ${slug}\nname: ${appName}\nversion: 1.0.0\nservice:\n  baseUrl: https://example.com\ntools:\n${tools}\n`;
  const uploaded = await page.request.post(`/api/v1/orgs/${orgId}/apps`, { headers, data: { manifest } });
  expect(uploaded.ok()).toBe(true);
  const detail = (await uploaded.json()).data;
  cleanup.add(() => page.request.delete(`/api/v1/orgs/${orgId}/apps/${detail.app.id}`, { headers }));
  const enabled = await page.request.put(endpoint, {
    headers,
    data: { sourceIds: [...baseline.sourceIds, detail.sourceId] },
  });
  expect(enabled.ok()).toBe(true);
  const total = (await enabled.json()).data.toolCount;
  expect(total).toBe(baseline.toolCount + 2);
  await page.reload();
  await pickAgent(page, agent);
  if (width === 1280) {
    await expect(page.getByText(`${total} tool`, { exact: true })).toBeVisible();
    const otherTab = await page.context().newPage();
    try {
      const toggle = otherTab.getByRole("switch", { name: appName, exact: true });
      const save = otherTab.getByRole("button", { name: "Lưu thay đổi", exact: true });
      await otherTab.goto(`/agents/${agent.id}?tab=tools`);
      await otherTab.bringToFront();
      await expect(toggle).toBeChecked();
      await toggle.click();
      await Promise.all([otherTab.waitForResponse(isToolSourcesSave), save.click()]);
      await expect(otherTab.getByText("Đã lưu công cụ", { exact: true })).toBeVisible();
      await page.bringToFront();
      // Headless Playwright keeps every page focused; deliver the browser event of a real tab return.
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await expect(page.getByText(`${baseline.toolCount} tool`, { exact: true })).toBeVisible();
      await otherTab.bringToFront();
      await toggle.click();
      const [restored] = await Promise.all([otherTab.waitForResponse(isToolSourcesSave), save.click()]);
      expect(restored.ok()).toBe(true);
      // The shared bar leaves the accessibility tree once nothing is unsaved.
      await expect(otherTab.locator("[data-save-bar-visible]")).toHaveCount(0);
      await page.bringToFront();
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await expect(page.getByText(`${total} tool`, { exact: true })).toBeVisible();
    } finally {
      await otherTab.close();
    }
  }
  await page.getByLabel("Tin nhắn").fill("Tạo ghi chú để kiểm tra dừng khi chờ duyệt.");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  await expectParked(page, chatIdOf(page));
  await expect(page.getByRole("button", { name: "Gửi chỉ dẫn", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Dừng", exact: true })).toBeVisible();
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  for (const theme of ["light", "dark"]) {
    await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
    await page.waitForTimeout(SETTLE_MS);
    await page.screenshot({ path: `${OUT}/m3a-fu-1-pending-${width}-${theme}.png` });
  }
  let navigations = 0;
  page.on("framenavigated", () => {
    navigations += 1;
  });
  const stopResponse = page.waitForResponse(isStop);
  await page.getByRole("button", { name: "Dừng", exact: true }).click();
  expect((await stopResponse).status()).toBe(202);
  await expect(page.getByRole("region", { name: "Đã dừng", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Cho phép", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Dừng", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Gửi", exact: true })).toBeVisible();
  expect(navigations).toBe(0);
  for (const theme of ["light", "dark"]) {
    await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
    await page.waitForTimeout(SETTLE_MS);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await page.screenshot({ path: `${OUT}/m3a-fu-1-stopped-${width}-${theme}.png` });
  }
  expect(await storedRunStatus(page, chatIdOf(page))).toBe("cancelled");
  expect(errors).toEqual([]);
});

/**
 * The race of 3a.fu-4, played for real against the mock core (which answers Stop like core: 202 with the stored status
 * for a known run, 404 only for an unknown id): two tabs show the same pending approval, A allows it and the run goes
 * on to its end, then B presses Stop on a sign that is no longer open.
 */
test("a Stop in a second tab, after the first tab allowed the call, explains it and shows the final state", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await signIn(page);
  await page.getByLabel("Tin nhắn").fill("Kiểm tra dừng sau khi tab khác đã xử lý.");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  const chatId = chatIdOf(page);
  await expectParked(page, chatId);

  const tabB = await page.context().newPage();
  cleanup.add(() => tabB.close());
  tabB.on("pageerror", (error) => errors.push(error.message));
  tabB.on("console", (message) => message.type() === "error" && errors.push(message.text()));
  await tabB.goto(`/chat/${chatId}`);
  await expect(tabB.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });

  await page.bringToFront();
  await page.getByRole("button", { name: "Cho phép", exact: true }).click();
  await expect.poll(() => storedRunStatus(page, chatId), { timeout: RUN_TIMEOUT }).toBe("completed");
  await expect(page.getByRole("button", { name: "Dừng", exact: true })).toHaveCount(0);
  // What the continuation wrote after the call ran; B must end up showing it too.
  const finalAnswer = "Đã tạo issue CS-214";
  await expect(page.locator("article").last()).toContainText(finalAnswer);

  // B still draws the sign it loaded: nothing told it that A answered.
  await tabB.bringToFront();
  await expect(tabB.getByRole("button", { name: "Cho phép", exact: true })).toBeVisible();
  const stopResponse = tabB.waitForResponse(isStop);
  await tabB.getByRole("button", { name: "Dừng", exact: true }).click();
  const stop = await stopResponse;
  expect(stop.status()).toBe(202);
  expect((await stop.json()).data.status).toBe("resumed");
  const requestId = stop.headers()["x-request-id"] ?? "";
  expect(requestId).toMatch(/^req_/);

  const toast = tabB.getByRole("alert").filter({ hasText: "Yêu cầu duyệt đã được xử lý hoặc đã hết hạn." });
  await expect(toast).toBeVisible();
  await expect(toast).toContainText(requestId);
  // The thread shows what really happened (allowed, and the run went on), not "Đã dừng".
  await expect(tabB.getByRole("button", { name: "Cho phép", exact: true })).toHaveCount(0);
  await expect(tabB.getByRole("button", { name: "Dừng", exact: true })).toHaveCount(0);
  await expect(tabB.getByRole("region", { name: "Đã dừng", exact: true })).toHaveCount(0);
  await expect(tabB.getByRole("button", { name: "Gửi", exact: true })).toBeVisible();
  await expect(tabB.locator("article").last()).toContainText(finalAnswer);
  await expect(tabB.getByText("NOT_FOUND", { exact: true })).toHaveCount(0);
  await expect(tabB.getByText("RUN_NOT_ACTIVE", { exact: true })).toHaveCount(0);
  await tabB.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  for (const theme of ["light", "dark"]) {
    await tabB.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
    await tabB.waitForTimeout(SETTLE_MS);
    expect(await tabB.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
    await tabB.screenshot({ path: `${OUT}/m3a-fu-6-stale-stop-${info.project.name}-${theme}.png` });
  }
  expect(errors).toEqual([]);
});
