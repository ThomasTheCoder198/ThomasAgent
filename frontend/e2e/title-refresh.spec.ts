import { expect, test } from "@playwright/test";

import { chatIdOf, RUN_TIMEOUT, signIn } from "./helpers";

const NEW_CHAT_TITLE = "Hội thoại mới";

/**
 * A new conversation is named by its first run, after the page was drawn. When that stream ends the header and the
 * sidebar's Recent list read the stored title once, without leaving the chat or losing the thread.
 */
test("the header and Recent show a new chat's title as soon as its first answer ends", async ({
  page,
}, info) => {
  test.setTimeout(120_000);
  const errors: string[] = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await signIn(page);
  const question = `Tiêu đề thử ${Math.random().toString(36).slice(2, 8)}`;
  const heading = page.getByRole("heading", { level: 1 });
  await expect(heading).toHaveText(NEW_CHAT_TITLE);
  await page.getByLabel("Tin nhắn").fill(question);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible({ timeout: RUN_TIMEOUT });
  const chatId = chatIdOf(page);

  await expect(heading).toHaveText(question, { timeout: RUN_TIMEOUT });
  // The refresh re-rendered the route in place: same conversation URL, same thread, same pending sign.
  expect(chatIdOf(page)).toBe(chatId);
  await expect(page).toHaveURL(new RegExp(`/chat/${chatId}$`));
  await expect(page.getByRole("paragraph").filter({ hasText: question })).toBeVisible();
  await expect(page.getByRole("region", { name: "Cần bạn duyệt" })).toBeVisible();
  if (info.project.name === "desktop") {
    await expect(page.getByRole("link", { name: question })).toHaveAttribute("href", `/chat/${chatId}`);
  }
  expect(errors).toEqual([]);
});
