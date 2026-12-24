// @vitest-environment node
import { spawn } from "node:child_process";
import { expect, it } from "vitest";

const BOOT_TIMEOUT_MS = 30_000;

/** `npm run dev:mock` runs the fake core under plain Node, which has no `@/` alias; vitest would resolve it and hide that. */
it(
  "starts under plain Node",
  async () => {
    const server = spawn(process.execPath, ["mock-core/server.ts"], {
      env: { ...process.env, MOCK_CORE_PORT: "0" },
    });
    try {
      const outcome = await new Promise<string>((resolve) => {
        let errors = "";
        server.stderr.on("data", (chunk) => (errors += String(chunk)));
        server.stdout.on("data", (chunk) => String(chunk).includes("listening") && resolve("listening"));
        server.on("exit", () => resolve(errors));
      });
      expect(outcome).toBe("listening");
    } finally {
      server.kill();
    }
  },
  BOOT_TIMEOUT_MS,
);
