import { expect, test } from "@playwright/test";
import { signIn, apiSession } from "./helpers";
const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
let orgId: string;
test.beforeEach(async ({ page, request }, info) => {
  test.setTimeout(120000);
  await signIn(page, "/tools");
  const { headers } = await apiSession(page);
  const response = await page.request.post("/api/v1/orgs", {
    headers,
    data: { name: `Composio ${info.project.name} ${Date.now()}`, externalParsing: false },
  });
  expect(response.ok()).toBe(true);
  orgId = (await response.json()).data.id;
  await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}`);
  await page.context().addCookies([{ name: "thomas_org", value: orgId, url: page.url() }]);
  await page.goto("/tools");
});
test.afterEach(async ({ request }) => {
  if (orgId) await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}`);
});
test("write-only key, toolkits, refresh, policies, accounts and removal", async ({ page }, info) => {
  const errors: string[] = [],
    failures: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (["error", "warning"].includes(message.type())) errors.push(message.text());
  });
  page.on("response", (response) => {
    if (response.status() >= 400) failures.push(`${response.status()} ${response.url()}`);
  });
  const panel = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Composio", exact: true }) });
  await panel.getByRole("button", { name: "Thêm API key Composio" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByLabel("API key", { exact: true })).toHaveAttribute("type", "password");
  await dialog.getByLabel("API key", { exact: true }).fill("synthetic-browser-key");
  await dialog.getByRole("button", { name: "Lưu key" }).click();
  await expect(dialog).not.toBeVisible();
  await expect(panel.getByText("Đã đặt API key", { exact: true })).toBeVisible();
  await panel.getByLabel("Slug toolkit").fill("bad-slug");
  await panel.getByRole("button", { name: "Thêm toolkit" }).click();
  await expect(panel.getByRole("alert")).toBeVisible();
  await panel.getByLabel("Slug toolkit").fill("github");
  await panel.getByRole("button", { name: "Thêm toolkit" }).click();
  await expect(panel.getByRole("button", { name: "Bỏ toolkit github" })).toBeVisible();
  await panel.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  const policy = panel.getByRole("combobox", { name: /Chính sách.*COMPOSIO_MULTI_EXECUTE_TOOL/ });
  await expect(policy).toHaveText("Hỏi trước");
  for (const name of ["COMPOSIO_SEARCH_TOOLS", "COMPOSIO_GET_TOOL_SCHEMAS", "COMPOSIO_MANAGE_CONNECTIONS"])
    await expect(panel.getByRole("combobox", { name: new RegExp(`Chính sách.*${name}`) })).toHaveText(
      "Tự động",
    );
  for (const name of ["COMPOSIO_REMOTE_BASH_TOOL", "COMPOSIO_REMOTE_WORKBENCH"])
    await expect(panel.getByRole("combobox", { name: new RegExp(`Chính sách.*${name}`) })).toHaveText("Tắt");
  await policy.click();
  await page.getByRole("option", { name: "Tắt", exact: true }).click();
  await expect(policy).toHaveText("Tắt");
  await panel.getByRole("button", { name: "Làm mới tài khoản" }).click();
  await expect(panel.getByText("ACTIVE", { exact: true })).toBeVisible();
  const response = await page.request.get(`/api/v1/orgs/${orgId}/composio`);
  const settings = (await response.json()).data;
  expect(settings.hasKey).toBe(true);
  expect(JSON.stringify(settings)).not.toContain("synthetic-browser-key");
  expect(settings.toolkits).toEqual(["github"]);
  await page.reload();
  await expect(policy).toHaveText("Tắt");
  for (const width of [390, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
      await panel
        .getByRole("heading", { name: "Composio", exact: true })
        .evaluate((element) => element.scrollIntoView({ block: "start" }));
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-2-${info.project.name}-${width}-${theme}.png`,
        fullPage: true,
      });
      await panel
        .getByRole("heading", { name: "Tài khoản đã kết nối" })
        .evaluate((element) => element.scrollIntoView({ block: "start" }));
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-2-${info.project.name}-${width}-${theme}-accounts.png`,
        fullPage: true,
      });
    }
  }
  await panel.getByRole("button", { name: "Thay API key" }).click();
  await expect(dialog.getByLabel("API key", { exact: true })).toHaveValue("");
  await page.keyboard.press("Escape");
  await panel.getByRole("button", { name: "Bỏ toolkit github" }).click();
  await expect(panel.getByRole("button", { name: "Làm mới công cụ", exact: true })).toHaveCount(0);
  await panel.getByRole("button", { name: "Xoá Composio" }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(panel.getByRole("button", { name: "Thêm API key Composio" })).toBeVisible();
  expect(errors).toEqual([]);
  expect(failures).toEqual([]);
});
test("unavailable accounts show a recoverable failure and retain configuration", async ({
  page,
  request,
}) => {
  await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}&status=unavailable`);
  await page.reload();
  const panel = page
    .locator("section")
    .filter({ has: page.getByRole("heading", { name: "Composio", exact: true }) });
  await expect(panel.getByRole("status")).toContainText("Composio không khả dụng");
  await expect(panel.getByRole("alert")).toContainText("Mã yêu cầu");
  await expect(panel.getByRole("button", { name: "Làm mới tài khoản" })).toBeEnabled();
  await panel.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  await expect(panel.getByRole("status")).toContainText("Composio không khả dụng");
  await expect(panel.getByRole("button", { name: "Thay API key" })).toBeVisible();
});
