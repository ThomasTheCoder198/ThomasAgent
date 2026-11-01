import { expect, test } from "@playwright/test";
import { signIn } from "./helpers";
test("uploads, changes policy, activates, and deletes a Custom App", async ({ page }, info) => {
  test.setTimeout(60000);
  const token = Date.now().toString(36);
  const slug = `tool${info.project.name}${token}`,
    name = `Sample ${info.project.name} ${token}`;
  const manifest = (version: string) =>
    `schemaVersion: 1\nid: ${slug}\nname: ${name}\nversion: ${version}\nservice:\n  baseUrl: https://app.example\ntools:\n  - name: create_note\n    description: Create a note\n    route: /tools/create_note\n    readOnly: false\n    public: false\n    inputSchema: {type: object, additionalProperties: false}\n  - name: echo_time\n    description: Read the time\n    route: /tools/echo_time\n    readOnly: true\n    public: true\n    inputSchema: {type: object, additionalProperties: false}\n`;
  await signIn(page, "/tools");
  await page.getByRole("button", { name: "Tải manifest" }).first().click();
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog.getByText("Dán hoặc chọn manifest.")).toBeVisible();
  await page.screenshot({
    path: `../docs/superpowers/reports/m3a-tools-${info.project.name}-upload-validation.png`,
  });
  await dialog.getByLabel("Manifest (YAML)").fill(manifest("1.0.0"));
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await page.screenshot({ path: `../docs/superpowers/reports/m3a-tools-${info.project.name}-index.png` });
  await page.getByRole("link", { name: new RegExp(name) }).click();
  await expect(page.getByRole("heading", { name, exact: true })).toBeVisible();
  await expect(page.getByRole("switch", { name: /Công khai.*create_note/ })).toBeDisabled();
  const policy = page.getByRole("combobox", { name: /Chính sách.*create_note/ });
  await policy.click();
  await page.getByRole("option", { name: "Tắt", exact: true }).click();
  await expect(page.getByText("Đã lưu cài đặt công cụ")).toBeVisible();
  await page.reload();
  await expect(policy).toHaveText("Tắt");
  await page.getByRole("switch", { name: /Công khai.*echo_time/ }).click();
  await expect(page.getByRole("switch", { name: /Công khai.*echo_time/ })).toBeChecked();
  await page.getByRole("button", { name: "Tải manifest" }).click();
  await dialog.getByLabel("Chọn tệp").setInputFiles({
    name: "manifest.yaml",
    mimeType: "application/yaml",
    buffer: Buffer.from(manifest("1.1.0")),
  });
  await expect(dialog.getByLabel("Manifest (YAML)")).toHaveValue(manifest("1.1.0"));
  await dialog.getByRole("button", { name: "Tải lên", exact: true }).click();
  await expect(dialog).not.toBeVisible();
  await page.getByRole("button", { name: "Kích hoạt 1.1.0", exact: true }).click();
  await expect(page.getByText("Đã kích hoạt phiên bản", { exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kích hoạt 1.0.0", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Kích hoạt 1.1.0", exact: true })).toHaveCount(0);
  await page.reload();
  await page.waitForLoadState("networkidle");
  const contract = await page.request.get("/app-contract.md");
  expect(contract.ok()).toBeTruthy();
  expect(await contract.text()).toContain("schemaVersion");
  for (const width of [390, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    for (const theme of ["light", "dark"]) {
      await page.evaluate((value) => {
        document.documentElement.setAttribute("data-theme", value);
      }, theme);
      await expect(page.locator("html")).toHaveAttribute("data-theme", theme);
      await expect(page.locator("body")).toBeVisible();
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
      ).toBeTruthy();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3a-tools-${info.project.name}-${width}-${theme}.png`,
        fullPage: true,
      });
      if (width === 390 || width === 1280) {
        await page
          .locator("section")
          .filter({ has: page.getByRole("heading", { name: "Kết nối", exact: true }) })
          .screenshot({
            path: `../docs/superpowers/reports/m3a-tools-${info.project.name}-${width}-${theme}-connection.png`,
          });
        await page.getByRole("heading", { name, exact: true }).scrollIntoViewIfNeeded();
      }
    }
  }
  await page.getByRole("button", { name: "Xoá", exact: true }).click();
  const confirmation = page.getByRole("alertdialog");
  await expect(confirmation.getByRole("button", { name: "Huỷ", exact: true })).toBeFocused();
  await page.screenshot({ path: `../docs/superpowers/reports/m3a-tools-${info.project.name}-delete.png` });
  await confirmation.getByRole("button", { name: "Xoá", exact: true }).click();
  await expect(page).toHaveURL(/\/tools$/);
  await expect(page.getByRole("link", { name: new RegExp(name) })).toHaveCount(0);
});
