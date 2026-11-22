import { describe, expect, it } from "vitest";

import nextConfig, { PROXY_TIMEOUT_MS } from "./next.config";

describe("next.config", () => {
  it("keeps proxied streams open longer than a whole run (spike S8)", () => {
    expect(PROXY_TIMEOUT_MS).toBe(360_000);
    expect(nextConfig.experimental?.proxyTimeout).toBe(PROXY_TIMEOUT_MS);
  });
});

describe("next.config and the service worker", () => {
  it("serves the worker uncached so a new deploy is picked up on the next navigation", async () => {
    const rules = (await nextConfig.headers?.()) ?? [];
    const sw = rules.find((rule) => rule.source === "/serwist/:path*");
    const value = (key: string) => sw?.headers.find((h) => h.key === key)?.value;
    expect(value("Cache-Control")).toBe("no-cache, no-store, must-revalidate");
    expect(value("Service-Worker-Allowed")).toBe("/");
  });

  it("keeps esbuild out of the server bundle (Serwist builds the worker with it)", () => {
    expect(nextConfig.serverExternalPackages).toContain("esbuild");
  });
});
