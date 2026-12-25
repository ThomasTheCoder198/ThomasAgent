import { expect, test } from "@playwright/test";
import { apiSession, chatIdOf, signIn } from "./helpers";

for (const theme of ["light", "dark"] as const) {
  test(`Composio source, mixed stations and collapsed warning (${theme})`, async ({ page }, info) => {
    test.setTimeout(120000);
    const width = info.project.name === "mobile" ? 390 : 1280;
    await page.setViewportSize({ width, height: 1000 });
    await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
    const errors: string[] = [],
      failures: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (message) => {
      if (["error", "warning"].includes(message.type())) errors.push(message.text());
    });
    page.on("response", (response) => {
      if (response.url().includes("/api/") && response.status() >= 400)
        failures.push(`${response.status()} ${response.url()}`);
    });
    await signIn(page, "/tools");
    const { headers } = await apiSession(page);
    const created = await page.request.post("/api/v1/orgs", {
      headers,
      data: { name: `Sources ${info.project.name} ${theme} ${Date.now()}`, externalParsing: false },
    });
    expect(created.ok()).toBe(true);
    const orgId = (await created.json()).data.id;
    const prefix = `/api/v1/orgs/${orgId}`;
    await page.context().addCookies([{ name: "thomas_org", value: orgId, url: page.url() }]);
    try {
      expect(
        (await page.request.put(`${prefix}/composio`, { headers, data: { toolkits: ["github"] } })).ok(),
      ).toBe(true);
      const refreshed = await page.request.post(`${prefix}/composio/refresh`, { headers });
      expect(refreshed.ok()).toBe(true);
      // The meta tools are a paged sub-resource, not part of the settings.
      const settings = (await refreshed.json()).data;
      const metaTools = (await (await page.request.get(`${prefix}/composio/tools`)).json()).data;
      expect(metaTools.map((tool: { modelName: string }) => tool.modelName)).toContain(
        "COMPOSIO_SEARCH_TOOLS",
      );
      const agent = (await (await page.request.get(`${prefix}/agents`)).json()).data[0];
      const endpoint = `${prefix}/agents/${agent.id}/tool-sources`;
      const baseline = (await (await page.request.get(endpoint)).json()).data;
      await page.goto(`/agents/${agent.id}?tab=tools`);
      const toggle = page.getByRole("switch", { name: "Composio", exact: true });
      await expect(toggle).toHaveCount(1);
      await expect(toggle).toBeEnabled();
      await expect(
        page.getByRole("region", { name: "Composio", exact: true }).getByText("4 công cụ", { exact: true }),
      ).toBeVisible();
      await toggle.click();
      await expect(
        page.getByText(`Agent đang dùng ${baseline.toolCount + 4} / 40 công cụ`, { exact: true }),
      ).toBeVisible();
      await page.getByRole("button", { name: "Lưu thay đổi", exact: true }).click();
      await expect(page.getByText("Đã lưu công cụ", { exact: true })).toBeVisible();
      await page.reload();
      await expect(toggle).toBeChecked();
      expect((await (await page.request.get(endpoint)).json()).data).toEqual({
        sourceIds: [settings.sourceId],
        toolCount: baseline.toolCount + 4,
        maxTools: baseline.maxTools,
      });
      await toggle.scrollIntoViewIfNeeded();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3b-tools-${width}-${theme}.png`,
        caret: "initial",
        fullPage: true,
        animations: "disabled",
      });
      expect(
        (await page.request.put(`${prefix}/composio`, { headers, data: { toolkits: ["github"] } })).ok(),
      ).toBe(true);
      await page.reload();
      await expect(toggle).toBeDisabled();
      await expect(toggle).toBeChecked();
      await expect(page.getByRole("link", { name: "Quản lý: Composio" })).toHaveAttribute(
        "href",
        "/tools?tab=composio",
      );
      expect((await page.request.post(`${prefix}/composio/refresh`, { headers })).ok()).toBe(true);
      await page.goto("/tools");
      const panel = page
        .locator("section")
        .filter({ has: page.getByRole("heading", { name: "Composio", exact: true }) });
      await expect(panel.getByText("Thời gian chờ", { exact: true })).toHaveCount(0);
      await expect(panel.getByText("Khi thất bại", { exact: true })).toHaveCount(0);
      await page.goto("/chat");
      if (width === 1280)
        await expect(page.getByText(`${baseline.toolCount + 4} tool`, { exact: true })).toBeVisible();
      // By role, not by label: a page still streaming in holds a hidden copy of the composer for a moment.
      await page.getByRole("textbox", { name: "Tin nhắn", exact: true }).fill("[mock:external-sources]");
      await page.keyboard.press("Enter");
      await expect(page.locator(".border-mcp canvas")).toBeVisible();
      await expect(page.locator(".border-cmp canvas")).toBeVisible();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3b-live-${width}-${theme}.png`,
        caret: "initial",
        animations: "disabled",
      });
      await expect(page.getByText("Đã lấy giờ và tìm công cụ GitHub.", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: /2 lần gọi công cụ/ }).click();
      await expect(page.getByText("Notes MCP", { exact: true })).toBeVisible();
      await expect(page.getByText("Composio", { exact: true })).toBeVisible();
      await page.getByRole("textbox", { name: "Tin nhắn", exact: true }).fill("[mock:composio-unavailable]");
      const streamed = page.waitForResponse(
        (r) => r.url().endsWith("/chat") && r.request().method() === "POST",
      );
      await page.keyboard.press("Enter");
      const notice = page.getByText("Không kết nối được Composio", { exact: true });
      await expect(page.getByText("Không thể tìm kiếm qua Composio lúc này.", { exact: true })).toBeVisible();
      await expect(notice).toBeVisible();
      await expect(notice).toHaveCount(1);
      const stream = (await (await streamed).body()).toString("utf8");
      expect(stream).toContain('"line":"composio","source":"Composio"');
      expect(stream).toContain('"key":"composio_unavailable"');
      const stored = (await (await page.request.get(`${prefix}/conversations/${chatIdOf(page)}`)).json())
        .data;
      expect(
        stored.messages.at(-1).parts.find((part: { type: string }) => part.type === "data-status").data,
      ).toEqual({ key: "composio_unavailable", label: "Không kết nối được Composio" });
      await page.reload();
      await expect(notice).toHaveCount(1);
      await expect(notice).toBeVisible();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3b-collapsed-${width}-${theme}.png`,
        caret: "initial",
        fullPage: true,
        animations: "disabled",
      });
      await page.getByRole("button", { name: /1 lần gọi công cụ/ }).click();
      await expect(notice).toHaveCount(1);
      await expect(notice).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3b-notice-${width}-${theme}.png`,
        caret: "initial",
        fullPage: true,
        animations: "disabled",
      });
      expect(errors).toEqual([]);
      expect(failures).toEqual([]);
    } finally {
      await page.request.delete(`${prefix}/composio`, { headers });
    }
  });
}
