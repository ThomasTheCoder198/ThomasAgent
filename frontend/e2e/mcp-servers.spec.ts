import { expect, test } from "@playwright/test";
import { signIn, apiSession } from "./helpers";
const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
const SHOTS = process.env.FB5C_SHOTS ?? "../.superpowers/sdd/2026-11-04-fb/design/fb5c";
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
  await page.getByRole("tab", { name: "Kết nối", exact: true }).click();
  await expect(page.getByRole("button", { name: "Kết nối", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Cần xác thực", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kết nối lại", exact: true })).toBeVisible();
  await page.reload();
  await page.getByRole("tab", { name: "Kết nối", exact: true }).click();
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
  await page.getByRole("tab", { name: "MCP client", exact: true }).click();
  await page.getByRole("button", { name: "Kết nối MCP server" }).click();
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
  const slug = `${info.project.name}notes`;
  const policy = page.getByRole("radiogroup", { name: new RegExp(`Chính sách · mcp_${slug}_search_notes$`) });
  const missingPolicy = page.getByRole("radiogroup", {
    name: new RegExp(`Chính sách · mcp_${slug}_add_note$`),
  });
  const tab = (label: string) => page.getByRole("tab", { name: label, exact: true });
  await expect(page.getByText("Chưa có công cụ hiện tại.", { exact: false })).toBeVisible();
  await tab("Kết nối").click();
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
  await expect(page.getByText("Đã làm mới công cụ", { exact: true }).last()).toBeVisible();
  await tab("Công cụ").click();
  await expect(policy).toBeVisible();
  await policy.getByRole("radio", { name: "Hỏi trước" }).click();
  await expect(policy.getByRole("radio", { name: "Hỏi trước" })).toBeChecked();
  await tab("Kết nối").click();
  await page.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  await expect(page.getByText("Đã làm mới công cụ", { exact: true }).last()).toBeVisible();
  await tab("Công cụ").click();
  await expect(page.getByText("Cần xem lại", { exact: true })).toBeVisible();
  await expect(missingPolicy.getByRole("radio", { name: "Tự động" })).toBeDisabled();
  await expect(page.getByText("Không còn trong danh sách công cụ mới nhất của máy chủ")).toBeVisible();
  await page.reload();
  await expect(policy.getByRole("radio", { name: "Hỏi trước" })).toBeChecked();
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.screenshot({
      path: `${SHOTS}/mcp-tools-${info.project.name}-${width}.png`,
      fullPage: true,
    });
  }
  await page.getByRole("button", { name: /Xem lại.*search_notes/ }).click();
  await expect(page.getByText("Cần xem lại", { exact: true })).toHaveCount(0);
  await page.reload();
  await expect(policy.getByRole("radio", { name: "Hỏi trước" })).toBeChecked();
  await page
    .getByRole("navigation", { name: "Breadcrumb" })
    .getByRole("link", { name: "MCP client", exact: true })
    .click();
  await tab("MCP client").click();
  const serverLink = page.getByRole("link", { name: new RegExp(name) });
  await expect(serverLink).toContainText("Đã kết nối");
  await expect(serverLink).toContainText(slug);
  await page.screenshot({ path: `${SHOTS}/mcp-index-${info.project.name}.png`, fullPage: true });
  await serverLink.click();
  await expect(policy.getByRole("radio", { name: "Hỏi trước" })).toBeChecked();
  await page.getByRole("button", { name: "Xoá", exact: true }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(page).toHaveURL(/\/tools$/);
  await tab("MCP client").click();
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
  await page.getByRole("tab", { name: "Kết nối", exact: true }).click();
  await page.getByRole("button", { name: "Thử kết nối", exact: true }).click();
  await expect(page.getByText("Không thể truy cập", { exact: true })).toBeVisible();
  await page.goto(`/tools/mcp/${server.id}?oauth=ok`);
  await expect(page.getByText("MCP client đã kết nối", { exact: true })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/tools/mcp/${server.id}$`));
  await page.goto(`/tools/mcp/${server.id}?oauth=error`);
  await expect(
    page.getByText("Không hoàn tất được đăng nhập OAuth cho kết nối MCP client.", { exact: true }),
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/tools/mcp/${server.id}$`));
});
