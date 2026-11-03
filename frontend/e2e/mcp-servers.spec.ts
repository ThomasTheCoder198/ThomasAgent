import { expect, test } from "@playwright/test";
import { signIn, apiSession } from "./helpers";
const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
test("OAuth Connect redirects to the authorization URL", async ({ page }, info) => {
  test.setTimeout(60000);
  await signIn(page, "/tools");
  const { headers, orgId } = await apiSession(page);
  const response = await page.request.post(`/api/v1/orgs/${orgId}/mcp-servers`, {
    headers,
    data: {
      name: "OAuth MCP",
      slug: `${info.project.name}oauth`,
      url: "https://oauth.example/mcp",
      transport: "streamable_http",
      authKind: "oauth",
    },
  });
  expect(response.ok()).toBe(true);
  const server = (await response.json()).data;
  await page.route("https://auth.example/**", (route) =>
    route.fulfill({ contentType: "text/html", body: "<h1>Mock authorization</h1>" }),
  );
  await page.goto(`/tools/mcp/${server.id}`);
  await expect(page.getByRole("button", { name: "Kết nối", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Cần xác thực", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kết nối lại", exact: true })).toBeVisible();
  await page.reload();
  await page.getByRole("button", { name: "Kết nối lại", exact: true }).click();
  await expect(page).toHaveURL(/https:\/\/auth.example\/authorize\?state=/);
  await expect(page.getByRole("heading", { name: "Mock authorization" })).toBeVisible();
});
test.beforeEach(async ({ request }, info) => {
  await request.post(`${mockUrl}/__mock/reset?mcp=1&prefix=${info.project.name}`);
});
test.afterEach(async ({ request }, info) => {
  await request.post(`${mockUrl}/__mock/reset?mcp=1&prefix=${info.project.name}`);
});
test("add, authenticate, test, refresh, set policy, review and delete MCP server", async ({ page }, info) => {
  const name = `Notes MCP ${info.project.name}`;
  test.setTimeout(120000);
  const errors: string[] = [],
    badResponses: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (["error", "warning"].includes(message.type())) errors.push(message.text());
  });
  page.on("response", (response) => {
    if (response.status() >= 400) badResponses.push(`${response.status()} ${response.url()}`);
  });
  await signIn(page, "/tools");
  await page.getByRole("button", { name: "Thêm máy chủ MCP" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Tên", { exact: true }).fill(name);
  await dialog.getByLabel("Slug", { exact: true }).fill(`${info.project.name}notes`);
  await dialog.getByLabel("URL máy chủ").fill("https://notes.example/mcp");
  await dialog.getByRole("combobox", { name: "Xác thực" }).click();
  await page.getByRole("option", { name: "API key qua header" }).click();
  await dialog.getByLabel("Tên header").fill("Authorization");
  await dialog.getByRole("button", { name: "Thêm máy chủ", exact: true }).click();
  await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
  if (info.project.name === "mobile")
    await expect(page.getByRole("button", { name: "Mở menu" })).toHaveCount(1);
  await expect(page.getByText("Chưa kiểm tra", { exact: true }).first()).toBeVisible();
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Cần xác thực", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Đặt thông tin xác thực", exact: true }).click();
  await dialog.getByLabel("Giá trị header").fill("Bearer throwaway");
  await dialog.getByRole("button", { name: "Lưu thông tin xác thực" }).click();
  await expect(dialog).not.toBeVisible();
  await expect(page.getByText("Đã đặt", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Đã kết nối", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  const policy = page.getByRole("combobox", { name: /Chính sách.*search_notes/ });
  await expect(policy).toBeVisible();
  await policy.click();
  await page.getByRole("option", { name: "Hỏi trước", exact: true }).click();
  await expect(policy).toHaveText("Hỏi trước");
  await page.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  await expect(page.getByText("Cần xem lại", { exact: true })).toBeVisible();
  await page.getByText("Công cụ không còn trên máy chủ (1)", { exact: true }).click();
  await expect(page.getByRole("combobox", { name: /Chính sách.*add_note/ })).toBeDisabled();
  await page.reload();
  await expect(policy).toHaveText("Hỏi trước");
  await page.getByText("Công cụ không còn trên máy chủ (1)", { exact: true }).click();
  for (const width of [390, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => document.documentElement.setAttribute("data-theme", value), theme);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await page.getByRole("heading", { name, exact: true }).scrollIntoViewIfNeeded();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-1-${info.project.name}-${width}-${theme}.png`,
        fullPage: true,
      });
      await page.getByRole("button", { name: /Xem lại.*search_notes/ }).scrollIntoViewIfNeeded();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-1-${info.project.name}-${width}-${theme}-tools.png`,
        fullPage: true,
      });
    }
  }
  await page.getByRole("button", { name: /Xem lại.*search_notes/ }).click();
  await expect(page.getByText("Cần xem lại", { exact: true })).toHaveCount(0);
  await page.reload();
  await expect(policy).toHaveText("Hỏi trước");
  await page.getByRole("link", { name: "Về Công cụ", exact: true }).click();
  const serverLink = page.getByRole("link", { name: new RegExp(name) });
  await expect(serverLink).toContainText("Đã kết nối");
  await expect(serverLink).toContainText(`${info.project.name}notes`);
  await serverLink.click();
  await expect(policy).toHaveText("Hỏi trước");
  await page.getByRole("button", { name: "Xoá", exact: true }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(page).toHaveURL(/\/tools$/);
  await expect(page.getByRole("link", { name: new RegExp(name) })).toHaveCount(0);
  expect(errors).toEqual([]);
  expect(badResponses).toEqual([]);
});
test("unreachable state and OAuth return feedback", async ({ page }, info) => {
  test.setTimeout(60000);
  await signIn(page, "/tools");
  const { headers, orgId } = await apiSession(page);
  const response = await page.request.post(`/api/v1/orgs/${orgId}/mcp-servers`, {
    headers,
    data: {
      name: "Offline",
      slug: `${info.project.name}offline`,
      url: "https://unreachable.example/mcp",
      transport: "sse",
      authKind: "none",
    },
  });
  expect(response.ok()).toBe(true);
  const server = (await response.json()).data;
  await page.goto(`/tools/mcp/${server.id}`);
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Không thể truy cập", { exact: true })).toBeVisible();
  await page.goto(`/tools/mcp/${server.id}?oauth=ok`);
  await expect(page.getByText("Đã kết nối máy chủ MCP", { exact: true })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/tools/mcp/${server.id}$`));
  await page.goto(`/tools/mcp/${server.id}?oauth=error`);
  await expect(
    page.getByText("Không hoàn tất được đăng nhập OAuth với máy chủ MCP.", { exact: true }),
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/tools/mcp/${server.id}$`));
});
