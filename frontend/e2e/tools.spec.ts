import { expect, test, type Page } from "@playwright/test";
import { signIn, apiSession } from "./helpers";

/**
 * FB-5c on the fake core: the Tools index and an App detail with tabs, the 5-per-page Pager over the paged
 * sub-resources, the three-way policy group and the "Chi tiết" panel. Screenshots for the report go to FB5C_SHOTS.
 */
const mockUrl = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
const SHOTS = process.env.FB5C_SHOTS ?? "../.superpowers/sdd/2026-11-04-fb/design/fb5c";
const TOOL_COUNT = 7;
const PAGE_SIZE = 5;
const CALL_COUNT = 7;
const LONG_DESCRIPTION =
  "Tạo một ghi chú mới trong sổ với tiêu đề, nội dung Markdown, thẻ và ngày nhắc, rồi trả về mã ghi chú và liên kết để mở nó ngay.";

const toolName = (n: number) => `tool_${String.fromCharCode(96 + n)}`;

function manifest(slug: string, name: string, version: string) {
  const tools = Array.from({ length: TOOL_COUNT }, (_, i) => {
    const n = i + 1;
    return `  - name: ${toolName(n)}\n    description: ${n === 1 ? LONG_DESCRIPTION : `Tool number ${n}`}\n    route: /tools/${toolName(n)}\n    readOnly: ${n % 2 === 0}\n    public: ${n === 2}\n    inputSchema: {type: object, additionalProperties: false}\n`;
  }).join("");
  return `schemaVersion: 1\nid: ${slug}\nname: ${name}\nversion: ${version}\nservice:\n  baseUrl: https://app.example\ntools:\n${tools}`;
}

const group = (page: Page, slug: string, n: number) =>
  page.getByRole("radiogroup", { name: new RegExp(`Chính sách · app_${slug}_${toolName(n)}$`) });

async function assertNoOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test("uploads an App, pages its tools, saves a policy, activates a version and deletes it", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  const token = Date.now().toString(36);
  // "Aa" sorts first, so the new App is on the first page of the Apps tab whatever else the fake holds.
  const slug = `tool${info.project.name}${token}`,
    name = `Aa Sample ${info.project.name} ${token}`;
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));

  await signIn(page, "/tools");
  await page.getByRole("button", { name: "Tải manifest" }).first().click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog.getByText("Dán hoặc chọn manifest.")).toBeVisible();
  await dialog.getByLabel("Manifest (YAML)").fill(manifest(slug, name, "1.0.0"));
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog).not.toBeVisible();

  // Index: three tabs, no count pills, the App as a ruled row on the first page.
  await expect(page.getByRole("tab", { name: "Apps", exact: true })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("tab", { name: "Máy chủ MCP", exact: true })).toBeVisible();
  const row = page.getByRole("link", { name: new RegExp(name) });
  await expect(row).toHaveAccessibleName(name);
  await expect(row).not.toContainText("Mở ›");
  await expect(row).toContainText(`${slug} · v1.0.0`);
  await expect(row).toContainText("Đang hoạt động");
  await assertNoOverflow(page);
  await page.screenshot({ path: `${SHOTS}/tools-index-${info.project.name}.png`, fullPage: true });

  await row.click();
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
  const breadcrumb = page.getByRole("navigation", { name: "Breadcrumb" });
  await expect(breadcrumb.getByRole("link", { name: "Apps", exact: true })).toHaveAttribute(
    "href",
    "/tools?tab=apps",
  );
  await expect(breadcrumb.getByRole("link", { name: "Công cụ", exact: true })).toHaveAttribute(
    "href",
    "/tools",
  );
  for (const tab of ["Công cụ", "Phiên bản", "Kết nối", "Lịch sử gọi"])
    await expect(page.getByRole("tab", { name: tab, exact: true })).toBeVisible();

  // Tools: five on the first page, the other two after Trang sau.
  await expect(group(page, slug, PAGE_SIZE)).toBeVisible();
  await expect(group(page, slug, PAGE_SIZE + 1)).toHaveCount(0);
  const long = page.getByTitle(LONG_DESCRIPTION);
  await expect(long).toBeVisible();
  expect(await long.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  await assertNoOverflow(page);
  await page.screenshot({ path: `${SHOTS}/app-tools-${info.project.name}.png`, fullPage: true });

  // One-tap policy, saved at once and read back after a reload.
  await group(page, slug, 1).getByRole("radio", { name: "Tắt" }).click();
  await expect(page.getByText("Đã lưu cài đặt công cụ")).toBeVisible();
  await expect(group(page, slug, 1).getByRole("radio", { name: "Tắt" })).toBeChecked();
  await page.reload();
  await expect(group(page, slug, 1).getByRole("radio", { name: "Tắt" })).toBeChecked();

  // "Chi tiết" opens the panel with the full text and the widget switch; tool_b allows public in its manifest.
  await page.getByRole("button", { name: new RegExp(`^Chi tiết · app_${slug}_tool_a`) }).click();
  await expect(page.getByText(LONG_DESCRIPTION, { exact: true }).last()).toBeVisible();
  await expect(page.getByRole("switch", { name: new RegExp(`Công khai.*${toolName(1)}`) })).toBeDisabled();
  await page.getByRole("button", { name: new RegExp(`^Chi tiết · app_${slug}_tool_b`) }).click();
  const publicSwitch = page.getByRole("switch", { name: new RegExp(`Công khai.*${toolName(2)}`) });
  await publicSwitch.click();
  await expect(publicSwitch).toBeChecked();
  await expect(page.getByText("Công khai", { exact: true }).first()).toBeVisible();
  await page.screenshot({ path: `${SHOTS}/app-tools-detail-${info.project.name}.png`, fullPage: true });

  const nav = page.getByRole("navigation", { name: "Phân trang" });
  await nav.getByRole("button", { name: "Trang sau" }).click();
  await expect(group(page, slug, TOOL_COUNT)).toBeVisible();
  await expect(group(page, slug, 1)).toHaveCount(0);
  await expect(nav.getByRole("button", { name: "Trang sau" })).toBeDisabled();
  await nav.getByRole("button", { name: "Trang trước" }).click();
  await expect(group(page, slug, 1)).toBeVisible();

  // Versions: upload 1.1.0 from a file, activate it from the Phiên bản tab.
  await page.getByRole("button", { name: "Tải manifest" }).click();
  await dialog.getByLabel("Chọn tệp").setInputFiles({
    name: "manifest.yaml",
    mimeType: "application/yaml",
    buffer: Buffer.from(manifest(slug, name, "1.1.0")),
  });
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await page.getByRole("tab", { name: "Phiên bản", exact: true }).click();
  await expect(page.getByRole("button", { name: "Kích hoạt 1.1.0", exact: true })).toBeVisible();
  await page.screenshot({ path: `${SHOTS}/app-versions-${info.project.name}.png`, fullPage: true });
  await page.getByRole("button", { name: "Kích hoạt 1.1.0", exact: true }).click();
  await expect(page.getByText("Đã kích hoạt phiên bản", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kích hoạt 1.0.0", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kích hoạt 1.1.0", exact: true })).toHaveCount(0);

  // Connection facts.
  await page.getByRole("tab", { name: "Kết nối", exact: true }).click();
  await expect(page.getByText("Audience", { exact: true })).toBeVisible();
  const contract = await page.request.get("/app-contract.md");
  expect(contract.ok()).toBe(true);
  expect(await contract.text()).toContain("schemaVersion");

  // Call history: seeded on the fake, five per page.
  const { orgId } = await apiSession(page);
  await page.request.post(
    `${mockUrl}/__mock/tool-calls-seed?orgId=${orgId}&slug=${slug}&count=${CALL_COUNT}`,
  );
  await page.getByRole("tab", { name: "Lịch sử gọi", exact: true }).click();
  await expect(page.getByText("app_seeded_tool_5", { exact: true })).toBeVisible();
  await expect(page.getByText("app_seeded_tool_6", { exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Trang sau" }).click();
  await expect(page.getByText("app_seeded_tool_7", { exact: true })).toBeVisible();
  await expect(page.getByText("app_seeded_tool_1", { exact: true })).toHaveCount(0);
  await assertNoOverflow(page);
  await page.screenshot({ path: `${SHOTS}/app-calls-${info.project.name}.png`, fullPage: true });

  await page.getByRole("button", { name: "Xoá", exact: true }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(page).toHaveURL(/\/tools$/);
  await expect(page.getByRole("link", { name: new RegExp(name) })).toHaveCount(0);
  expect(errors).toEqual([]);
});

test("the Apps tab pages seven Apps five at a time and ?tab= selects the tab", async ({ page }, info) => {
  test.setTimeout(120_000);
  await signIn(page, "/tools");
  const { headers, orgId } = await apiSession(page);
  const token = Date.now().toString(36);
  // At least seven Apps now exist in this org, whatever else the fake holds.
  for (let n = 1; n <= TOOL_COUNT; n++) {
    const slug = `pg${info.project.name}${token}${n}`;
    const created = await page.request.post(`/api/v1/orgs/${orgId}/apps`, {
      headers,
      data: { manifest: manifest(slug, `AAA${token} ${info.project.name} ${n}`, "1.0.0"), activate: true },
    });
    expect(created.ok()).toBe(true);
  }
  await page.goto("/tools");
  const rows = page.getByRole("region", { name: "Danh sách App" }).getByRole("link");
  await expect(rows).toHaveCount(PAGE_SIZE);
  const nav = page.getByRole("navigation", { name: "Phân trang" });
  await expect(nav).toContainText("Trang 1");
  const firstPage = await rows.allTextContents();
  await nav.getByRole("button", { name: "Trang sau" }).click();
  await expect(nav).toContainText("Trang 2");
  await expect(rows.first()).not.toHaveText(firstPage[0] ?? "");
  expect(await rows.count()).toBeGreaterThan(0);
  await nav.getByRole("button", { name: "Trang trước" }).click();
  await expect(nav).toContainText("Trang 1");
  expect(await rows.allTextContents()).toEqual(firstPage);

  await page.getByRole("tab", { name: "Máy chủ MCP", exact: true }).click();
  await expect(page).toHaveURL(/[?&]tab=mcp/);
  await page.reload();
  await expect(page.getByRole("tab", { name: "Máy chủ MCP", exact: true })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await page.goto("/tools?tab=bogus");
  await expect(page.getByRole("tab", { name: "Apps", exact: true })).toHaveAttribute("aria-selected", "true");
  await assertNoOverflow(page);
});
