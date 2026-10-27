import { expect, test, type Page, type TestInfo } from "@playwright/test";

import { RUN_TIMEOUT, signIn } from "./helpers";

/**
 * M4.2-5: the full Run Inspector (waterfall, step detail, Phoenix link), Settings → Jobs and the ingest health, against
 * the fake core (`mock-core/inspector.ts`, `jobs.ts`, the `[mock:unpriced]` marker and an org named `...!down`).
 * The dead letters are shared state in the fake, so the tests that change them run in order on the desktop project
 * only; the Inspector and the read-only pages run on both.
 */
const MOCK_CORE_URL = process.env.MOCK_CORE_URL ?? "http://localhost:8787";
const QUESTION = "Chính sách hoàn tiền 2026 thay đổi gì so với bản 2024?";
const STEPS_LIST = "Các bước của lượt chạy";
const TRACE_LINK = "Mở trace trong Phoenix";
const INSPECT_BUTTON = "Mở Run Inspector";
const INGEST_SECTION = "Nạp tài liệu";
const CHAT_SECTION = "Lượt chat";
const KB_PURGE_SECTION = "Dọn Knowledge Base";
const NO_JOBS = "Không có job lỗi.";

async function ask(page: Page, question: string) {
  const field = page.getByLabel("Tin nhắn");
  // The count can change between the check and the fill while the route fades, so they retry together.
  await expect(async () => {
    await expect(field).toHaveCount(1);
    await field.fill(question);
  }).toPass();
  await page.keyboard.press("Enter");
}

/** Sends a question and opens the Inspector once the scripted run has stopped at its approval sign. */
async function openInspectorAfterRun(page: Page, question: string) {
  await signIn(page);
  await ask(page, question);
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  await page.getByRole("button", { name: INSPECT_BUTTON }).first().click();
  await expect(page.getByRole("list", { name: STEPS_LIST })).toBeVisible({ timeout: RUN_TIMEOUT });
}

const section = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const rows = (page: Page, name: string) => section(page, name).getByRole("listitem");

test.describe("inspector", () => {
  test("the Inspector tab draws every step with its cost, opens a step and links to its Phoenix trace", async ({
    page,
  }) => {
    await openInspectorAfterRun(page, QUESTION);
    const steps = page.getByRole("list", { name: STEPS_LIST });
    await expect(steps.getByRole("listitem")).toHaveCount(8);
    await expect(steps.getByRole("button", { name: /Định tuyến/ })).toContainText("$");

    await steps.getByRole("button", { name: /Công cụ · kb_search/ }).click();
    await expect(page.getByText("Truy vấn đã gửi")).toBeVisible();
    await expect(page.getByText("Đoạn được chọn")).toBeVisible();
    const link = page.getByRole("link", { name: TRACE_LINK });
    await expect(link).toHaveAttribute("href", /\/redirects\/traces\/[0-9a-f]{32}$/);
    await expect(link).toHaveAttribute("target", "_blank");
    await expect(link).toHaveAttribute("rel", "noreferrer");

    // The tool that ragx never served has no trace, so it has no link.
    await steps.getByRole("button", { name: /Công cụ · kb_search/ }).click();
    await steps.getByRole("button", { name: /Công cụ · linear_create_issue/ }).click();
    await expect(page.getByRole("link", { name: TRACE_LINK })).toHaveCount(0);
  });

  test("a run with an unpriced call says so and shows the rewritten search", async ({ page }) => {
    await openInspectorAfterRun(page, `${QUESTION} [mock:unpriced]`);
    const steps = page.getByRole("list", { name: STEPS_LIST });
    await expect(
      steps.getByRole("button", { name: /Model/ }).filter({ hasText: "chưa rõ chi phí" }),
    ).toHaveCount(1);
    await expect(page.getByText(/1 lệnh gọi chưa rõ chi phí/)).toBeVisible();
    await steps.getByRole("button", { name: /Viết lại truy vấn/ }).click();
    await expect(page.getByText(/Core không lưu nội dung bản viết lại/)).toBeVisible();
    await expect(page.getByRole("link", { name: TRACE_LINK })).toBeVisible();
  });

  test("copies the request id", async ({ page, context }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await openInspectorAfterRun(page, QUESTION);
    await page.getByRole("button", { name: "Sao chép mã yêu cầu" }).click();
    await expect(page.getByRole("button", { name: "Đã sao chép mã yêu cầu" })).toBeVisible();
    expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(/^req_r-\d{4}-mock$/);
  });
});

test.describe("jobs", () => {
  test.describe.configure({ mode: "serial" });
  test.skip(
    ({ isMobile }) => isMobile,
    "the dead letters are shared state; the phone layout is checked in the captures",
  );

  test.beforeEach(async ({ request }) => {
    await request.post(`${MOCK_CORE_URL}/__mock/reset?jobs=1`);
  });

  test("Settings leads to the failed jobs, grouped by source, with the count listed", async ({ page }) => {
    await signIn(page, "/settings");
    await expect(page.getByRole("heading", { name: "Job lỗi", level: 2 })).toBeVisible();
    await expect(page.getByText("Đang liệt kê 4 job lỗi")).toBeVisible();
    await page.getByRole("link", { name: "Mở danh sách job lỗi" }).click();
    await expect(page).toHaveURL(/\/settings\/jobs$/);
    await expect(page.getByRole("heading", { level: 1, name: "Job lỗi" })).toBeVisible();
    await expect(rows(page, CHAT_SECTION)).toHaveCount(1);
    await expect(rows(page, INGEST_SECTION)).toHaveCount(2);
    await expect(rows(page, KB_PURGE_SECTION)).toHaveCount(1);
    // Chat runs cannot be replayed: the note stands where the button would be.
    await expect(section(page, CHAT_SECTION).getByText(/Lượt chat không chạy lại được/)).toBeVisible();
    await expect(section(page, CHAT_SECTION).getByRole("button", { name: "Chạy lại" })).toHaveCount(0);
  });

  test("replays one entry, then all of a source after a confirmation, then discards a chat run", async ({
    page,
  }) => {
    await signIn(page, "/settings/jobs");
    await expect(rows(page, INGEST_SECTION)).toHaveCount(2);

    await rows(page, INGEST_SECTION).first().getByRole("button", { name: "Chạy lại", exact: true }).click();
    await expect(page.getByText("Đã chạy lại 1 job")).toBeVisible();
    await expect(rows(page, INGEST_SECTION)).toHaveCount(1);

    await section(page, INGEST_SECTION).getByRole("button", { name: "Chạy lại tất cả" }).click();
    const dialog = page.getByRole("alertdialog");
    await expect(dialog).toContainText("Chạy lại mọi job lỗi của Nạp tài liệu?");
    await dialog.getByRole("button", { name: "Chạy lại tất cả" }).click();
    await expect(section(page, INGEST_SECTION).getByText(NO_JOBS)).toBeVisible();

    await section(page, CHAT_SECTION).getByRole("button", { name: /^Bỏ/ }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Bỏ", exact: true }).click();
    await expect(page.getByText("Đã bỏ job lỗi.")).toBeVisible();
    await expect(section(page, CHAT_SECTION).getByText(NO_JOBS)).toBeVisible();
  });

  test("a second tab that already discarded the entry ends on the real list", async ({ page }) => {
    await signIn(page, "/settings/jobs");
    await expect(rows(page, KB_PURGE_SECTION)).toHaveCount(1);
    // Another tab discards it first (the fake core has no other client, so the page does it with its own session).
    await page.evaluate(async () => {
      const csrf =
        document.cookie
          .split("; ")
          .find((c) => c.startsWith("thomas_csrf="))
          ?.split("=")[1] ?? "";
      const orgs = await (await fetch("/api/v1/orgs")).json();
      const org = orgs.data[0].id;
      const list = await (await fetch(`/api/v1/orgs/${org}/jobs/dead-letters`)).json();
      const purge = list.data.find((s: { source: string }) => s.source.endsWith("kb.purge.requested"));
      await fetch(
        `/api/v1/orgs/${org}/jobs/dead-letters/${encodeURIComponent(purge.source)}/${encodeURIComponent(purge.entries[0].entryId)}`,
        { method: "DELETE", headers: { "X-CSRF-Token": decodeURIComponent(csrf) } },
      );
    });
    await rows(page, KB_PURGE_SECTION).first().getByRole("button", { name: /^Bỏ/ }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Bỏ", exact: true }).click();
    await expect(page.getByText("Không tìm thấy job lỗi này.")).toBeVisible();
    await expect(section(page, KB_PURGE_SECTION).getByText(NO_JOBS)).toBeVisible();
  });

  test("ragx down: its sources say they could not load, core's chat runs still list, Usage says why", async ({
    page,
  }, testInfo) => {
    await createDownOrg(page, testInfo);
    await page.goto("/settings/jobs");
    await expect(section(page, INGEST_SECTION).getByText("Không tải được nguồn này")).toBeVisible();
    await expect(section(page, INGEST_SECTION).getByText(/Mã yêu cầu req_/)).toBeVisible();
    await expect(section(page, KB_PURGE_SECTION).getByText("Không tải được nguồn này")).toBeVisible();
    await expect(section(page, INGEST_SECTION).getByText(NO_JOBS)).toHaveCount(0);
    await expect(section(page, INGEST_SECTION).getByRole("button", { name: "Chạy lại tất cả" })).toHaveCount(
      0,
    );
    await expect(rows(page, CHAT_SECTION)).toHaveCount(1);

    await page.goto("/usage");
    await expect(page.getByRole("heading", { name: INGEST_SECTION, level: 2 })).toBeVisible();
    await expect(
      page.getByRole("region", { name: INGEST_SECTION }).getByText("Không tải được tình trạng nạp tài liệu"),
    ).toBeVisible();
  });
});

test("Usage shows the current org's ingest health with the file status badges", async ({ page }) => {
  await signIn(page, "/usage");
  const ingest = page.getByRole("region", { name: INGEST_SECTION });
  await expect(ingest).toBeVisible();
  await expect(ingest.getByText("Lỗi", { exact: true })).toBeVisible();
  await expect(ingest.getByText("Tệp chờ lâu nhất từ")).toBeVisible();
});

/** The same flow the Knowledge Base spec uses: a name ending in `!down` makes the fake's ragx answer 503. */
async function createDownOrg(page: Page, testInfo: TestInfo) {
  await signIn(page);
  await page.getByRole("button", { name: /Đổi tổ chức/ }).click();
  await page.getByRole("menuitem", { name: "Tổ chức mới" }).click();
  await page.getByLabel("Tên").fill(`Jobs-${testInfo.project.name}-${Date.now()} !down`);
  await page.getByRole("button", { name: "Tạo tổ chức" }).click();
  await expect(page.getByRole("heading", { name: "Không tải được trang" })).toBeVisible();
}

/** Review captures (excluded from the default run by `grepInvert`): `SCREENS=1 bunx playwright test e2e/inspector-jobs.spec.ts`. */
const OUT = "../docs/superpowers/reports";
const VIEWPORTS = {
  "1440x900": { width: 1440, height: 900 },
  "390x844": { width: 390, height: 844 },
} as const;
const MODES = ["light", "dark"] as const;
const SETTLE_MS = 600;

async function theme(page: Page, value: (typeof MODES)[number]) {
  await page.evaluate((t) => {
    localStorage.setItem("theme", t);
    document.documentElement.setAttribute("data-theme", t);
  }, value);
}

async function shot(page: Page, name: string, size: string, mode: string) {
  // The Next dev indicator is not part of the product UI.
  await page.addStyleTag({ content: "nextjs-portal{display:none!important}" });
  await page.waitForTimeout(SETTLE_MS);
  await page.screenshot({ path: `${OUT}/m4-4.2-5-mock-${name}-${size}-${mode}.png` });
}

/** Both themes of whatever is on screen. */
async function bothModes(page: Page, name: string, size: string, then?: () => Promise<void>) {
  for (const mode of MODES) {
    await theme(page, mode);
    await then?.();
    await shot(page, name, size, mode);
  }
}

async function runAndOpenInspector(page: Page, question: string) {
  await page.goto("/chat");
  await ask(page, question);
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  await page.getByRole("button", { name: INSPECT_BUTTON }).first().click();
  await expect(page.getByRole("list", { name: STEPS_LIST })).toBeVisible({ timeout: RUN_TIMEOUT });
}

test.describe("captures", () => {
  test.use({ reducedMotion: "reduce" });
  test.skip(({ isMobile }) => isMobile, "captures set their own viewports");

  test("@screens inspector, jobs and ingest health", async ({ page, request }) => {
    test.setTimeout(420_000);
    await request.post(`${MOCK_CORE_URL}/__mock/reset?jobs=1`);
    await page.setViewportSize(VIEWPORTS["1440x900"]);
    await signIn(page);
    for (const [size, viewport] of Object.entries(VIEWPORTS)) {
      await page.setViewportSize(viewport);
      await runAndOpenInspector(page, QUESTION);
      await bothModes(page, "inspector-waterfall", size);
      const row = page.getByRole("button", { name: /Công cụ · kb_search/ });
      await row.click();
      await row.scrollIntoViewIfNeeded();
      await bothModes(page, "inspector-step-detail", size, () => row.scrollIntoViewIfNeeded());
      await runAndOpenInspector(page, `${QUESTION} [mock:unpriced]`);
      await page.getByRole("button", { name: /Viết lại truy vấn/ }).click();
      await bothModes(page, "inspector-unpriced", size);

      await page.goto("/settings");
      await page.getByRole("heading", { name: "Job lỗi", level: 2 }).scrollIntoViewIfNeeded();
      await bothModes(page, "settings-jobs-row", size);
      await page.goto("/settings/jobs");
      await expect(rows(page, INGEST_SECTION)).toHaveCount(2);
      await bothModes(page, "jobs", size);
      await rows(page, INGEST_SECTION).first().getByRole("button", { name: "Bỏ" }).click();
      await bothModes(page, "jobs-discard-confirm", size);
      await page.keyboard.press("Escape");
      await page.goto("/usage");
      await page.getByRole("region", { name: INGEST_SECTION }).scrollIntoViewIfNeeded();
      await bothModes(page, "usage-ingest-health", size, () =>
        page.getByRole("region", { name: INGEST_SECTION }).scrollIntoViewIfNeeded(),
      );
    }
  });

  test("@screens ragx down: jobs and ingest health", async ({ page }, testInfo) => {
    test.setTimeout(240_000);
    await page.setViewportSize(VIEWPORTS["1440x900"]);
    await createDownOrg(page, testInfo);
    for (const [size, viewport] of Object.entries(VIEWPORTS)) {
      await page.setViewportSize(viewport);
      await page.goto("/settings/jobs");
      await expect(section(page, INGEST_SECTION).getByText("Không tải được nguồn này")).toBeVisible();
      await bothModes(page, "jobs-ragx-down", size);
      await page.goto("/usage");
      await expect(
        page
          .getByRole("region", { name: INGEST_SECTION })
          .getByText("Không tải được tình trạng nạp tài liệu"),
      ).toBeVisible();
      await bothModes(page, "usage-ingest-down", size, () =>
        page.getByRole("region", { name: INGEST_SECTION }).scrollIntoViewIfNeeded(),
      );
    }
  });
});
