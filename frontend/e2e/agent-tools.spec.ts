import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";

test("enables Apps, keeps stored selection, protects drafts and reports source errors", async ({
  page,
}, info) => {
  test.setTimeout(120000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await signIn(page, "/agents");
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const headers = { "X-CSRF-Token": csrf };
  const orgs = (await (await page.request.get("/api/v1/orgs")).json()).data;
  const orgId = orgs[0].id;
  const agents = (await (await page.request.get(`/api/v1/orgs/${orgId}/agents`)).json()).data;
  const agent = agents[info.project.name === "mobile" ? 1 : 0];
  const slug = `at${info.project.name}${Date.now().toString(36)}`;
  const name = `Sample ${info.project.name}`;
  const manifest = `schemaVersion: 1\nid: ${slug}\nname: ${name}\nversion: 1.0.0\nservice:\n  baseUrl: https://example.com\ntools:\n  - name: echo_time\n    description: Time\n    route: /time\n    readOnly: true\n    inputSchema: {type: object, additionalProperties: false}\n`;
  const uploaded = await page.request.post(`/api/v1/orgs/${orgId}/apps`, { headers, data: { manifest } });
  expect(uploaded.ok()).toBeTruthy();
  const detail = (await uploaded.json()).data;
  const url = `/agents/${agent.id}?tab=tools`;
  const endpoint = `/api/v1/orgs/${orgId}/agents/${agent.id}/tool-sources`;
  await page.goto(url);
  const toggle = page.getByRole("switch", { name, exact: true });
  await expect(toggle).not.toBeChecked();
  const baseline = (await (await page.request.get(endpoint)).json()).data;
  await toggle.click();
  await page.getByRole("button", { name: "Lưu công cụ", exact: true }).click();
  await expect(page.getByText("Đã lưu công cụ", { exact: true })).toBeVisible();
  const stored = (await (await page.request.get(endpoint)).json()).data;
  expect(stored.sourceIds).toContain(detail.sourceId);
  expect(stored.toolCount).toBe(baseline.toolCount + 1);
  await page.reload();
  await expect(toggle).toBeChecked();
  await toggle.click();
  await page.getByRole("tab", { name: "Tổng quan", exact: true }).click();
  const confirm = page.getByRole("alertdialog");
  await expect(confirm).toBeVisible();
  await confirm.getByRole("button", { name: "Tiếp tục chỉnh sửa" }).click();
  await expect(toggle).not.toBeChecked();
  await page.getByRole("button", { name: "Hoàn tác", exact: true }).click();
  await expect(toggle).toBeChecked();
  for (const width of [390, 768, 1280]) {
    await page.setViewportSize({ width, height: 1000 });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
      await toggle.scrollIntoViewIfNeeded();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({
        path: `../docs/superpowers/reports/m3a-agent-tools-${info.project.name}-${width}-${theme}.png`,
        fullPage: true,
      });
    }
  }
  await page.route(`**${endpoint}`, async (route) => {
    if (route.request().method() !== "PUT") return route.fallback();
    await route.fulfill({
      status: 400,
      contentType: "application/json",
      body: JSON.stringify({
        error: {
          code: "VALIDATION_FAILED",
          message: "Invalid",
          details: { fields: [{ field: "sourceIds", code: "TOO_MANY_TOOLS" }] },
          requestId: "req_agent_tools",
        },
      }),
    });
  });
  await toggle.click();
  await page.getByRole("button", { name: "Lưu công cụ", exact: true }).click();
  await expect(
    page.getByText("Quá nhiều công cụ cho một Agent (giới hạn 40).", { exact: true }),
  ).toBeVisible();
  await expect(toggle).not.toBeChecked();
  await page.screenshot({
    path: `../docs/superpowers/reports/m3a-agent-tools-${info.project.name}-field-error.png`,
    fullPage: true,
  });
  await page.getByRole("button", { name: "Hoàn tác", exact: true }).click();
  await page.unroute(`**${endpoint}`);
  await page.request.put(endpoint, { headers, data: { sourceIds: baseline.sourceIds } });
  await page.request.delete(`/api/v1/orgs/${orgId}/apps/${detail.app.id}`, { headers });
  expect(errors).toEqual([]);
});
