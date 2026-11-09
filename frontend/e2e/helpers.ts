import { expect, type Page } from "@playwright/test";

/** Playwright's default caret hiding mutates SSR controls and can race React hydration. */
export async function capturePage(page: Page, options: Parameters<Page["screenshot"]>[0] = {}) {
  return page.screenshot({ ...options, caret: "initial" });
}

export const owner = {
  email: process.env.CORE_AUTH_OWNER_EMAIL ?? "",
  password: process.env.CORE_AUTH_OWNER_PASSWORD ?? "",
};

/** The first request for a route on a cold `next dev` compiles it, which can take longer than the 5 s expect default. */
const COLD_COMPILE_TIMEOUT = 25_000; // under the 30 s test timeout, or it could never fire

export async function signIn(page: Page, next = "/chat") {
  await page.goto(`/login?next=${encodeURIComponent(next)}`);
  await page.getByLabel("Email").fill(owner.email);
  await page.getByLabel("Mật khẩu").fill(owner.password);
  await page.getByRole("button", { name: "Đăng nhập" }).click();
  await expect(page).toHaveURL(new RegExp(`${next}$`), { timeout: COLD_COMPILE_TIMEOUT });
  // The URL changes before the page is drawn; a cold compile of the route can still be running.
  await expect(page.getByRole("main")).toBeVisible({ timeout: COLD_COMPILE_TIMEOUT });
}

/** Scripted runs take several seconds at normal speed. */
export const RUN_TIMEOUT = 30_000;

/** Real runs call a real model through ragx; a whole run may take up to the 5-minute run deadline. */
export const REAL_RUN_TIMEOUT = 300_000;

/** Ids the owner provisions before a real run (see e2e/real-core.README.md). */
export const realEnv = {
  orgId: process.env.E2E_ORG_ID ?? "",
  secondOrgId: process.env.E2E_SECOND_ORG_ID ?? "",
  question: process.env.E2E_QUESTION ?? "",
};

/** The signed-in browser's own API access: the CSRF header of its session and the first org. */
export async function apiSession(page: Page) {
  const csrf = (await page.context().cookies()).find((cookie) => cookie.name === "thomas_csrf")?.value ?? "";
  const orgs = (await (await page.request.get("/api/v1/orgs")).json()).data as { id: string }[];
  const orgId = orgs[0]?.id;
  if (!orgId) throw new Error("the signed-in owner has no organization");
  return { headers: { "X-CSRF-Token": csrf }, orgId };
}

/**
 * Work a test must undo even when it fails halfway: register each undo as the state is created and run them from
 * `afterEach`, newest first. A failed undo never hides the test's own failure.
 */
export class Cleanup {
  private undo: Array<() => Promise<unknown>> = [];

  add(undo: () => Promise<unknown>) {
    this.undo.push(undo);
  }

  async run() {
    const pending = this.undo.reverse();
    this.undo = [];
    for (const undo of pending) await undo().catch(() => undefined);
  }
}

export type TestAgent = { id: string; name: string };

/**
 * The mock core is shared by every project and spec that runs at once, and an Agent's tool selection is state of that
 * Agent. A test that changes tools makes an Agent of its own (named by label, project and a random suffix), so no other
 * test reads or overwrites it; `cleanup` deletes it.
 */
export async function createTestAgent(page: Page, cleanup: Cleanup, label: string): Promise<TestAgent> {
  const { headers, orgId } = await apiSession(page);
  const agents = (await (await page.request.get(`/api/v1/orgs/${orgId}/agents`)).json()).data as {
    kbId: string;
  }[];
  const kbId = agents[0]?.kbId;
  if (!kbId) throw new Error("the org has no Agent to take a Knowledge Base from");
  const name = `E2E ${label} ${Math.random().toString(36).slice(2, 8)}`;
  const created = await page.request.post(`/api/v1/orgs/${orgId}/agents`, {
    headers,
    data: { name, kbId },
  });
  expect(created.ok()).toBe(true);
  const id = (await created.json()).data.id as string;
  cleanup.add(() => page.request.delete(`/api/v1/orgs/${orgId}/agents/${id}`, { headers }));
  return { id, name };
}

/** A new chat starts on the org's first Agent; the header chip is the picker for any other (R12). */
export async function pickAgent(page: Page, agent: TestAgent) {
  await page.getByRole("button", { name: /^Agent:/ }).click();
  await page.getByRole("menuitemradio", { name: new RegExp(agent.name) }).click();
  await expect(page.getByRole("button", { name: `Agent: ${agent.name}` })).toBeVisible();
}

/** The stored status of a conversation's latest run, as core answers it to this session. */
export async function storedRunStatus(page: Page, chatId: string): Promise<string | undefined> {
  const { orgId } = await apiSession(page);
  const res = await page.request.get(`/api/v1/orgs/${orgId}/conversations/${chatId}`);
  return res.ok() ? (await res.json()).data.lastRun?.status : undefined;
}

/**
 * The run is parked in the store, not only drawn on screen: the sign shows while the stream is still closing, and a
 * Stop sent in that gap meets a run that still runs, which no real owner can do.
 */
export async function expectParked(page: Page, chatId: string) {
  await expect.poll(() => storedRunStatus(page, chatId), { timeout: RUN_TIMEOUT }).toBe("awaiting_approval");
}

/** The id the first send gave the conversation: the route follows it as soon as the message is sent. */
export function chatIdOf(page: Page): string {
  return new URL(page.url()).pathname.split("/").at(-1) ?? "";
}
