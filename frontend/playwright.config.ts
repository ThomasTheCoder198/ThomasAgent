import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  // A cold `next dev` compiles each route on its first request, which can take longer than the 5 s default.
  expect: { timeout: 15_000 },
  // Review captures run on demand (`SCREENS=1`); the real-core suite needs the full stack and real keys (`REAL_CORE=1`).
  grepInvert: new RegExp(
    [process.env.SCREENS ? null : "@screens", process.env.REAL_CORE ? null : "@real"]
      .filter(Boolean)
      .join("|") || "$^",
  ),
  // The app picks its locale from Accept-Language; the owner's default is Vietnamese.
  use: { baseURL: process.env.WEB_BASE_URL ?? "http://localhost:3000", locale: "vi-VN" },
  projects: [
    { name: "desktop", use: { ...devices["Desktop Chrome"] } },
    { name: "mobile", use: { ...devices["Pixel 7"] } },
  ],
});
