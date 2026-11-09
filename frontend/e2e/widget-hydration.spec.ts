import { expect, test } from "@playwright/test";

import { capturePage, realEnv, signIn } from "./helpers";

test("@real widget capture before hydration leaves control styles intact", async ({ page }, testInfo) => {
  const agentId = process.env.E2E_WIDGET_AGENT_ID;
  test.skip(
    !realEnv.orgId || !agentId,
    "E2E_ORG_ID and E2E_WIDGET_AGENT_ID must identify an existing widget",
  );
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("console", (message) => {
    if (message.type() === "error") errors.push(message.text());
  });
  page.on("pageerror", (error) => errors.push(error.message));
  await signIn(page);
  await page.goto(`/orgs/${realEnv.orgId}/knowledge-bases`);

  await page.addInitScript(() => {
    const mutations: string[] = [];
    Object.assign(window, { screenshotCaretMutations: mutations });
    new MutationObserver((records) => {
      for (const record of records) {
        const element = record.target;
        if (
          element instanceof HTMLElement &&
          element.matches("input,textarea") &&
          (element.style.caretColor === "transparent" || record.oldValue?.includes("caret-color"))
        ) {
          mutations.push(element.tagName);
        }
      }
    }).observe(document, {
      subtree: true,
      attributes: true,
      attributeFilter: ["style"],
      attributeOldValue: true,
    });
  });

  // Hold client code so the capture is guaranteed to see SSR controls, even on a fast machine.
  let releaseScripts!: () => void;
  const scripts = new Promise<void>((resolve) => {
    releaseScripts = resolve;
  });
  await page.route(/\/_next\/.*\.js(?:\?.*)?$/, async (route) => {
    await scripts;
    await route.continue();
  });
  try {
    await page.goto(`/agents/${agentId}?tab=widget`, { waitUntil: "commit" });
    await expect(page.getByRole("switch")).toBeVisible();
    await capturePage(page, { path: testInfo.outputPath("widget-before-hydration.png") });
  } finally {
    releaseScripts();
  }
  await page.waitForLoadState("load");
  const greeting = page.locator("textarea");
  await greeting.fill("Hydration regression");
  await expect(page.getByText("20/280", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => Reflect.get(window, "screenshotCaretMutations"))).toEqual([]);
  expect(errors).toEqual([]);
  await capturePage(page, { path: testInfo.outputPath("widget-after-hydration.png") });
});
