import { expect, test } from "@playwright/test";
import {
  apiSession,
  chatIdOf,
  Cleanup,
  createTestAgent,
  pickAgent,
  signIn,
  storedRunStatus,
} from "./helpers";

for (const theme of ["light", "dark"] as const) {
  test(`MCP enablement, total, stations and unavailable status (${theme})`, async ({ page }, info) => {
    test.setTimeout(120000);
    const cleanup = new Cleanup();
    const width = info.project.name === "mobile" ? 390 : 1280;
    await page.setViewportSize({ width, height: 1000 });
    await page.addInitScript((value) => localStorage.setItem("theme", value), theme);
    const errors: string[] = [],
      failures: string[] = [],
      chatStatuses: number[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    page.on("console", (message) => {
      if (["error", "warning"].includes(message.type())) errors.push(message.text());
    });
    page.on("response", (response) => {
      if (response.url().includes("/api/") && response.status() >= 400)
        failures.push(`${response.status()} ${response.url()}`);
      if (response.url().endsWith("/chat") && response.request().method() === "POST")
        chatStatuses.push(response.status());
    });
    try {
      await signIn(page, "/agents");
      const { orgId, headers } = await apiSession(page);
      const agent = await createTestAgent(page, cleanup, `MCP ${info.project.name}`);
      const prefix = `/api/v1/orgs/${orgId}`;
      const slug = `mc${crypto.randomUUID().replaceAll("-", "").slice(0, 14)}`;
      const response = await page.request.post(`${prefix}/mcp-servers`, {
        headers,
        data: {
          name: slug,
          slug,
          url: "https://example.com/mcp",
          transport: "streamable_http",
          authKind: "none",
        },
      });
      expect(response.status()).toBe(201);
      const server = (await response.json()).data;
      cleanup.add(() => page.request.delete(`${prefix}/mcp-servers/${server.id}`, { headers }));
      const refreshed = await page.request.post(`${prefix}/mcp-servers/${server.id}/refresh`, { headers });
      expect(refreshed.ok()).toBe(true);
      const tools = (await (await page.request.get(`${prefix}/mcp-servers/${server.id}/tools`)).json()).data;
      await page.goto(`/tools/mcp/${server.id}`);
      await expect(page.getByText(tools[0].modelName, { exact: true })).toBeVisible();
      await expect(page.getByText("Thời gian chờ", { exact: true })).toHaveCount(0);
      await expect(page.getByText("Khi thất bại", { exact: true })).toHaveCount(0);
      expect(
        (
          await page.request.patch(`${prefix}/tools/${tools[0].id}`, { headers, data: { policy: "off" } })
        ).ok(),
      ).toBe(true);
      for (const [suffix, url, authKind] of [
        ["d", "https://unreachable.example/mcp", "none"],
        ["a", "https://example.com/mcp", "header"],
      ]) {
        const blocked = await page.request.post(`${prefix}/mcp-servers`, {
          headers,
          data: {
            name: `${slug}${suffix}`,
            slug: `${slug}${suffix}`,
            url,
            authKind,
            transport: "streamable_http",
            ...(authKind === "header" ? { headerName: "X-Test-Key" } : {}),
          },
        });
        expect(blocked.status()).toBe(201);
        const row = (await blocked.json()).data;
        cleanup.add(() => page.request.delete(`${prefix}/mcp-servers/${row.id}`, { headers }));
        expect((await page.request.post(`${prefix}/mcp-servers/${row.id}/test`, { headers })).ok()).toBe(
          true,
        );
      }
      const endpoint = `${prefix}/agents/${agent.id}/tool-sources`;
      const baseline = (await (await page.request.get(endpoint)).json()).data;
      await page.goto(`/agents/${agent.id}?tab=tools`);
      const toggle = page.getByRole("switch", { name: slug, exact: true });
      await expect(page.getByRole("switch", { name: `${slug}d`, exact: true })).toBeDisabled();
      await expect(page.getByRole("switch", { name: `${slug}a`, exact: true })).toBeDisabled();
      await expect(toggle).not.toBeChecked();
      await toggle.click();
      await expect(
        page.getByText(`Agent đang dùng ${baseline.toolCount + 1} / 40 công cụ`, { exact: true }),
      ).toBeVisible();
      const saved = page.waitForResponse((r) => r.url().endsWith(endpoint) && r.request().method() === "PUT");
      await page.getByRole("button", { name: "Lưu thay đổi", exact: true }).click();
      expect((await saved).ok()).toBe(true);
      await expect(page.getByText("Đã lưu công cụ", { exact: true })).toBeVisible();
      await page.reload();
      await expect(toggle).toBeChecked();
      await toggle.scrollIntoViewIfNeeded();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3-tools-${width}-${theme}.png`,
        caret: "initial",
        animations: "disabled",
        fullPage: true,
      });
      await page.goto("/chat");
      await pickAgent(page, agent);
      if (width === 1280)
        await expect(page.getByText(`${baseline.toolCount + 1} tool`, { exact: true })).toBeVisible();
      await page.getByLabel("Tin nhắn", { exact: true }).fill("[mock:mcp]");
      await page.keyboard.press("Enter");
      await expect(page.locator(".border-mcp").first()).toBeVisible();
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3-live-${width}-${theme}.png`,
        caret: "initial",
        animations: "disabled",
      });
      await expect(page.getByText("Giờ từ Notes MCP: 12:00 UTC.", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: /1 lần gọi công cụ/ }).click();
      await expect(page.getByText("Notes MCP", { exact: true })).toBeVisible();
      await page.getByLabel("Tin nhắn", { exact: true }).fill("[mock:mcp-unavailable]");
      const unavailableResponse = page.waitForResponse(
        (r) => r.url().endsWith("/chat") && r.request().method() === "POST",
      );
      await page.keyboard.press("Enter");
      await expect(page.getByText("Không thể lấy giờ từ Notes MCP lúc này.", { exact: true })).toBeVisible();
      await expect.poll(() => storedRunStatus(page, chatIdOf(page))).toBe("completed");
      const statusData = {
        label: "Không kết nối được Notes MCP",
        key: "mcp_unavailable",
      };
      const stream = (await (await unavailableResponse).body()).toString("utf8");
      const status = stream
        .split("\n")
        .filter((line) => line.startsWith("data: {"))
        .map((line) => JSON.parse(line.slice("data: ".length)))
        .find((part) => part.type === "data-status");
      expect(status.data).toEqual(statusData);
      const stored = (await (await page.request.get(`${prefix}/conversations/${chatIdOf(page)}`)).json())
        .data;
      expect(
        stored.messages.at(-1).parts.find((part: { type: string }) => part.type === "data-status").data,
      ).toEqual(statusData);
      // Source warnings remain visible while the steps are collapsed (F2).
      await expect(page.getByText(statusData.label, { exact: true })).toBeVisible();
      await page
        .getByRole("button", { name: /1 lần gọi công cụ/ })
        .last()
        .click();
      await expect(
        page.getByText(statusData.label, {
          exact: true,
        }),
      ).toBeVisible();
      await page.reload();
      // A page still streaming in can hold a hidden copy for a moment, so wait for the visible one before counting.
      const notice = page.getByText(statusData.label, { exact: true });
      await expect(notice.filter({ visible: true })).toBeVisible();
      await expect(notice).toHaveCount(1);
      await page
        .getByRole("button", { name: /1 lần gọi công cụ/ })
        .last()
        .click();
      await expect(
        page.getByText(statusData.label, {
          exact: true,
        }),
      ).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await page.screenshot({
        path: `../docs/superpowers/reports/m3b-3b.6-3-chat-${width}-${theme}.png`,
        caret: "initial",
        animations: "disabled",
        fullPage: true,
      });
      expect(chatStatuses).toEqual([200, 200]);
      expect(failures).toEqual([]);
      expect(errors).toEqual([]);
    } finally {
      await cleanup.run();
    }
  });
}
