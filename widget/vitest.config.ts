import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    environment: "happy-dom",
    environmentOptions: {
      happyDOM: {
        url: "https://host.example/page",
        settings: { handleDisabledFileLoadingAsSuccess: true },
      },
    },
    include: ["test/**/*.test.ts", "test/**/*.test.mjs"],
  },
});
