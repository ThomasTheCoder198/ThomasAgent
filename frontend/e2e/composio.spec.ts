import { expect, test } from "@playwright/test";
import { signIn, apiSession } from "./helpers";
const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
const SHOTS = process.env.FB5C_SHOTS ?? "../.superpowers/sdd/2026-11-04-fb/design/fb5c";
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
  await page.goto("/tools?tab=composio");
});
test.afterEach(async ({ request }) => {
  if (orgId) await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}`);
});
test("platform configuration, toolkits, refresh, policies, accounts and org removal", async ({
  page,
}, info) => {
  const errors: string[] = [],
    failures: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (message) => {
    if (["error", "warning"].includes(message.type())) errors.push(message.text());
  });
  page.on("response", (response) => {
    if (response.status() >= 400) failures.push(`${response.status()} ${response.url()}`);
  });
  const panel = page.getByRole("tabpanel");
  await expect(panel.locator('input[type="password"]')).toHaveCount(0);
  // The catalog has no slug input: search by name, then Connect in one click (the mock authorizes at once).
  await expect(panel.getByLabel(/slug/i)).toHaveCount(0);
  await panel.getByLabel("Tìm toolkit").fill("github");
  const github = panel.getByRole("listitem").filter({ hasText: "GitHub" });
  await github.getByRole("button", { name: "Kết nối" }).click();
  await expect(github.getByText("Đã kết nối", { exact: true })).toBeVisible();
  await panel.getByRole("radio", { name: "Đã kết nối" }).click();
  await expect(panel.getByRole("listitem").filter({ hasText: "GitHub" })).toBeVisible();
  await panel.getByRole("radio", { name: "Tất cả" }).click();
  await panel.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  await expect(page.getByText("Đã làm mới công cụ", { exact: true }).last()).toBeVisible();
  const policyOf = (name: string) =>
    panel.getByRole("radiogroup", { name: new RegExp(`Chính sách · ${name}$`) });
  // Six meta tools: five on the first page (sorted by name), the sixth after Trang sau.
  const nav = panel.getByRole("navigation", { name: "Phân trang" }).first();
  const policy = policyOf("COMPOSIO_MULTI_EXECUTE_TOOL");
  await expect(policy.getByRole("radio", { name: "Hỏi trước" })).toBeChecked();
  for (const name of ["COMPOSIO_GET_TOOL_SCHEMAS", "COMPOSIO_MANAGE_CONNECTIONS"])
    await expect(policyOf(name).getByRole("radio", { name: "Tự động" })).toBeChecked();
  await expect(policyOf("COMPOSIO_REMOTE_BASH_TOOL").getByRole("radio", { name: "Tắt" })).toBeChecked();
  await expect(policyOf("COMPOSIO_SEARCH_TOOLS")).toHaveCount(0);
  await page.screenshot({ path: `${SHOTS}/composio-${info.project.name}.png`, fullPage: true });
  await policy.getByRole("radio", { name: "Tắt" }).click();
  await expect(policy.getByRole("radio", { name: "Tắt" })).toBeChecked();
  await nav.getByRole("button", { name: "Trang sau" }).click();
  await expect(policyOf("COMPOSIO_SEARCH_TOOLS").getByRole("radio", { name: "Tự động" })).toBeChecked();
  const response = await page.request.get(`/api/v1/orgs/${orgId}/composio`);
  const settings = (await response.json()).data;
  expect(settings.hasKey).toBe(true);
  expect(JSON.stringify(settings)).not.toContain("synthetic-browser-key");
  expect(settings.toolkits).toEqual(["github"]);
  await page.reload();
  await expect(policy.getByRole("radio", { name: "Tắt" })).toBeChecked();
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await page.screenshot({ path: `${SHOTS}/composio-${info.project.name}-${width}.png`, fullPage: true });
  }
  await panel.getByLabel("Tìm toolkit").fill("github");
  // The list reloads once the search settles; a dialog opened before that would go with the old row.
  await expect(panel.getByRole("region", { name: "Toolkit" }).getByRole("listitem")).toHaveCount(1);
  await panel
    .getByRole("listitem")
    .filter({ hasText: "GitHub" })
    .getByRole("button", { name: "Ngắt kết nối" })
    .click();
  const disconnect = page.getByRole("alertdialog");
  await disconnect.getByRole("button", { name: "Ngắt kết nối", exact: true }).click();
  await expect(disconnect).toHaveCount(0);
  await panel.getByRole("button", { name: "Gỡ Composio khỏi tổ chức", exact: true }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("heading", { name: "Gỡ Composio khỏi tổ chức" })).toBeVisible();
  await expect(confirmation).toContainText(
    "Key nền tảng không bị ảnh hưởng và các tổ chức khác vẫn giữ nguyên.",
  );
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(page.getByText("Đã gỡ Composio khỏi tổ chức", { exact: true }).last()).toBeVisible();
  await expect(panel.locator('input[type="password"]')).toHaveCount(0);
  expect(errors).toEqual([]);
  expect(failures).toEqual([]);
});
test("unavailable accounts show a recoverable failure and retain configuration", async ({
  page,
  request,
}) => {
  await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}&status=unavailable`);
  await page.reload();
  const panel = page.getByRole("tabpanel");
  await expect(panel.getByText("Composio không khả dụng")).toBeVisible();
  await panel.getByRole("button", { name: "Làm mới công cụ", exact: true }).click();
  await expect(panel.getByText("Composio không khả dụng").first()).toBeVisible();
  await expect(panel.getByLabel("Tìm toolkit")).toBeVisible();
});

test("missing platform configuration shows the administrator notice", async ({ page, request }) => {
  await request.post(`${mockUrl}/__mock/composio-reset?orgId=${orgId}&status=unconfigured`);
  await page.reload();
  await expect(
    page.getByText(
      "Composio ch\u01b0a \u0111\u01b0\u1ee3c c\u1ea5u h\u00ecnh cho n\u1ec1n t\u1ea3ng. Li\u00ean h\u1ec7 qu\u1ea3n tr\u1ecb vi\u00ean.",
    ),
  ).toBeVisible();
  await expect(page.locator('input[type="password"]')).toHaveCount(0);
});
