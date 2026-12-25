import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";

import { apiSession, signIn } from "./helpers";

/**
 * FB-5b on the fake core (which pages orgs, models, conversations and agents like core): the org switcher shows 5
 * orgs and loads the 6th when the menu scrolls, the mobile nav drawer keeps its close button inside the drawer, and
 * long names truncate. The fake core is shared, so every org name is unique per project and run; orgs are never deleted.
 */
const SWITCHER_PAGE = 5;
const ORGS_NEEDED = SWITCHER_PAGE + 1;
const LONG_NAME_LENGTH = 120;
const SWITCH_LABEL = /^Tổ chức: .*Đổi tổ chức$/;

const DRAWER_HEADER_PX = 72;

async function boxOf(locator: Locator) {
  const box = await locator.boundingBox();
  if (!box) throw new Error("element has no box");
  return box;
}

async function openNav(page: Page, testInfo: TestInfo) {
  if (testInfo.project.name === "mobile") await page.getByRole("button", { name: "Mở menu" }).click();
}

/** Makes sure the fake core has at least six orgs, so the switcher has a second page. */
async function ensureSixOrgs(page: Page, testInfo: TestInfo) {
  const { headers } = await apiSession(page);
  const listed = (await (await page.request.get("/api/v1/orgs?limit=200")).json()).data as unknown[];
  for (let i = listed.length; i < ORGS_NEEDED; i++) {
    const res = await page.request.post("/api/v1/orgs", {
      headers,
      data: { name: `Lists ${testInfo.project.name} ${Date.now()}-${i}`, externalParsing: false },
    });
    expect(res.ok()).toBe(true);
  }
}

test("the org switcher shows 5 orgs and loads the 6th when the menu scrolls", async ({ page }, testInfo) => {
  await signIn(page);
  await ensureSixOrgs(page, testInfo);
  await page.reload();
  const requests: string[] = [];
  page.on("request", (request) => {
    if (request.url().includes("/api/v1/orgs?")) requests.push(request.url());
  });
  await openNav(page, testInfo);
  await page.getByRole("button", { name: SWITCH_LABEL }).click();
  const menu = page.getByRole("menu");
  // Org rows are the titled menu items; picking one runs a server action, so they are not links.
  const orgLinks = menu.locator("[role='menuitem'][title]");
  await expect(orgLinks).toHaveCount(SWITCHER_PAGE);
  await expect(menu.getByRole("searchbox", { name: "Tìm tổ chức" })).toBeVisible();
  await orgLinks.last().scrollIntoViewIfNeeded();
  // The shared fake core may hold more than six orgs by now: scrolling brings in at least the 6th.
  await expect.poll(() => orgLinks.count(), { timeout: 10_000 }).toBeGreaterThanOrEqual(ORGS_NEEDED);
  await page.screenshot({ path: testInfo.outputPath(`org-menu-${testInfo.project.name}.png`) });
  expect(requests.some((url) => url.includes("limit=5") && url.includes("cursor="))).toBe(true);
});

test("the nav drawer closes from an X inside its header, with no sideways overflow", async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== "mobile", "the drawer only exists below md");
  await signIn(page);
  await page.getByRole("button", { name: "Mở menu" }).click();
  const drawer = page.getByRole("dialog", { name: "Điều hướng chính" });
  await expect(drawer).toBeVisible();
  // Measure once the slide-in has finished: the drawer rests against the left edge.
  await expect.poll(async () => (await drawer.boundingBox())?.x).toBe(0);
  const close = drawer.getByRole("button", { name: "Đóng menu" });
  await expect(close).toHaveCount(1);
  const drawerBox = await boxOf(drawer);
  const closeBox = await boxOf(close);
  expect(closeBox.x).toBeGreaterThanOrEqual(drawerBox.x);
  expect(closeBox.x + closeBox.width).toBeLessThanOrEqual(drawerBox.x + drawerBox.width);
  expect(closeBox.y).toBeLessThan(drawerBox.y + DRAWER_HEADER_PX);
  const overflow = await drawer.evaluate((el) => {
    const sidebar = el.querySelector("aside") ?? el;
    return {
      sidebar: sidebar.scrollWidth - sidebar.clientWidth,
      page: document.documentElement.scrollWidth - window.innerWidth,
    };
  });
  expect(overflow.sidebar).toBeLessThanOrEqual(0);
  expect(overflow.page).toBeLessThanOrEqual(0);
  await page.screenshot({ path: testInfo.outputPath("drawer-390.png") });
  // The org menu opens inside the drawer's width, not off to the side.
  await drawer.getByRole("button", { name: SWITCH_LABEL }).click();
  const menuBox = await boxOf(page.getByRole("menu"));
  expect(menuBox.x).toBeGreaterThanOrEqual(0);
  expect(menuBox.x + menuBox.width).toBeLessThanOrEqual(page.viewportSize()?.width ?? 0);
  await page.keyboard.press("Escape");
  await close.click();
  await expect(drawer).toBeHidden();
});

test("a 120-character org name truncates with an ellipsis and its full name in the title", async ({
  page,
}, testInfo) => {
  await signIn(page);
  const { headers } = await apiSession(page);
  const name = `${testInfo.project.name}-${Date.now()}-`.padEnd(LONG_NAME_LENGTH, "x");
  const created = await page.request.post("/api/v1/orgs", {
    headers,
    data: { name, externalParsing: false },
  });
  expect(created.ok()).toBe(true);
  const id = ((await created.json()).data as { id: string }).id;
  await page.goto(`/orgs/${id}/knowledge-bases`);
  await openNav(page, testInfo);
  const plateName = page.getByRole("button", { name: SWITCH_LABEL }).locator("[title]").first();
  await expect(plateName).toHaveAttribute("title", name);
  const style = await plateName.evaluate((el) => ({
    ellipsis: getComputedStyle(el).textOverflow,
    clipped: el.scrollWidth > el.clientWidth,
    page: document.documentElement.scrollWidth - window.innerWidth,
  }));
  expect(style.ellipsis).toBe("ellipsis");
  expect(style.clipped).toBe(true);
  expect(style.page).toBeLessThanOrEqual(0);
  await page.screenshot({ path: testInfo.outputPath(`truncation-${testInfo.project.name}.png`) });
});
