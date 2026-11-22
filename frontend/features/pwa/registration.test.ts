// @vitest-environment node
import { describe, expect, it } from "vitest";

import { SW_URL, serviceWorkerEnabled } from "./registration";

describe("service worker registration", () => {
  it("never registers under next dev, so development keeps no stale caches", () => {
    expect(serviceWorkerEnabled("development")).toBe(false);
    expect(serviceWorkerEnabled("test")).toBe(false);
  });

  it("registers in a production build", () => {
    expect(serviceWorkerEnabled("production")).toBe(true);
  });

  it("loads the worker from the Serwist route handler, scoped to the whole app", () => {
    expect(SW_URL).toBe("/serwist/sw.js");
  });
});
