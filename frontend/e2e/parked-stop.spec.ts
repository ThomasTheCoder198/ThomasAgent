import { expect, test } from "@playwright/test";

import { RUN_TIMEOUT, signIn } from "./helpers";

const OUT = "../docs/superpowers/reports";
const HEIGHT = 900;
const SETTLE_MS = 300;

test("parked Stop closes the approval without navigation and the chip includes App tools", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const width = info.project.name === "mobile" ? 390 : 1280;
  await page.setViewportSize({ width, height: HEIGHT });
  await signIn(page);
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const headers = { "X-CSRF-Token": csrf };
  const orgId = (await (await page.request.get("/api/v1/orgs")).json()).data[0].id;
  const agentId = (await (await page.request.get(`/api/v1/orgs/${orgId}/agents`)).json()).data[0].id;
  const endpoint = `/api/v1/orgs/${orgId}/agents/${agentId}/tool-sources`;
  const baseline = (await (await page.request.get(endpoint)).json()).data;
  const slug = `stop${info.project.name}${Date.now().toString(36)}`;
  const tools = ["first", "second"]
    .map(
      (name) =>
        `  - name: ${name}\n    description: Synthetic tool\n    route: /${name}\n    readOnly: true\n    inputSchema: {type: object, additionalProperties: false}`,
    )
    .join("\n");
  const manifest = `schemaVersion: 1\nid: ${slug}\nname: Stop fixture\nversion: 1.0.0\nservice:\n  baseUrl: https://example.com\ntools:\n${tools}\n`;
  const uploaded = await page.request.post(`/api/v1/orgs/${orgId}/apps`, { headers, data: { manifest } });
  expect(uploaded.ok()).toBe(true);
  const detail = (await uploaded.json()).data;
  try {
    const enabled = await page.request.put(endpoint, {
      headers,
      data: { sourceIds: [...baseline.sourceIds, detail.sourceId] },
    });
    expect(enabled.ok()).toBe(true);
    const total = (await enabled.json()).data.toolCount;
    expect(total).toBe(baseline.toolCount + 2);
    await page.reload();
    if (width === 1280) await expect(page.getByText(`${total} tool`, { exact: true })).toBeVisible();
    if (width === 1280) {
      const otherTab = await page.context().newPage();
      try {
        await otherTab.goto(`/agents/${agentId}?tab=tools`);
        await otherTab.bringToFront();
        await otherTab.getByRole("switch", { name: "Stop fixture", exact: true }).click();
        await otherTab.getByRole("button", { name: "Lưu công cụ", exact: true }).click();
        await expect(otherTab.getByText("Đã lưu công cụ", { exact: true })).toBeVisible();
        await page.bringToFront();
        // Headless Playwright keeps every page focused; deliver the browser event of a real tab return.
        await page.evaluate(() => window.dispatchEvent(new Event("focus")));
        await expect(page.getByText(`${baseline.toolCount} tool`, { exact: true })).toBeVisible();
        await otherTab.bringToFront();
        await otherTab.getByRole("switch", { name: "Stop fixture", exact: true }).click();
        await otherTab.getByRole("button", { name: "Lưu công cụ", exact: true }).click();
        await expect(otherTab.getByRole("button", { name: "Lưu công cụ", exact: true })).toBeDisabled();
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
    const stopResponse = page.waitForResponse(
      (response) => response.url().endsWith("/stop") && response.request().method() === "POST",
    );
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
    const chatId = new URL(page.url()).pathname.split("/").at(-1);
    const saved = (await (await page.request.get(`/api/v1/orgs/${orgId}/conversations/${chatId}`)).json())
      .data;
    expect(saved.lastRun.status).toBe("cancelled");
    expect(errors).toEqual([]);
  } finally {
    await page.request.put(endpoint, { headers, data: { sourceIds: baseline.sourceIds } });
    await page.request.delete(`/api/v1/orgs/${orgId}/apps/${detail.app.id}`, { headers });
  }
});

test("a missing parked Stop explains the race and reads the final station", async ({ page }, info) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await signIn(page);
  await page.getByLabel("Tin nhắn").fill("Kiểm tra dừng sau khi tab khác đã xử lý.");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  // The stored state has changed elsewhere; only this tab's Stop response is replaced with a missing-run refusal.
  await page.route("**/runs/*/stop", async (route) => {
    const stopped = await page.request.post(route.request().url(), { headers: { "X-CSRF-Token": csrf } });
    expect(stopped.status()).toBe(202);
    await route.fulfill({
      status: 404,
      contentType: "application/json",
      body: JSON.stringify({
        error: { code: "NOT_FOUND", message: "NOT_FOUND", requestId: "req_stale_stop" },
      }),
    });
  });
  await page.getByRole("button", { name: "Dừng", exact: true }).click();
  await expect(
    page.getByRole("alert").filter({ hasText: "Yêu cầu duyệt đã được xử lý hoặc đã hết hạn." }),
  ).toBeVisible();
  await expect(page.getByRole("alert").filter({ hasText: "req_stale_stop" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Đã dừng", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Cho phép", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Dừng", exact: true })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Gửi", exact: true })).toBeVisible();
  await expect(page.getByText("NOT_FOUND", { exact: true })).toHaveCount(0);
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: HEIGHT });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
      await page.waitForTimeout(SETTLE_MS);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({
        path: `${OUT}/m3a-3a.fu-4-stale-stop-${info.project.name}-${width}-${theme}.png`,
      });
    }
  }
  expect(errors).toEqual([]);
});
