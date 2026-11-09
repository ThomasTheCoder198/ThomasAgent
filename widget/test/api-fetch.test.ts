import { afterEach, expect, it, vi } from "vitest";
import { WidgetApi } from "../src/frame/client/api";
import type { Session } from "../src/frame/client/session";

afterEach(() => vi.unstubAllGlobals());

// Browsers throw "Illegal invocation" when fetch runs with any receiver but window. A fake fetch
// never does, so this stub reproduces the browser rule to catch a bare `fetch` stored on the API.
it("calls the global fetch without the WidgetApi as its receiver", async () => {
  const seen: unknown[] = [];
  vi.stubGlobal("fetch", function (this: unknown) {
    seen.push(this);
    if (this !== undefined && this !== globalThis) throw new TypeError("Illegal invocation");
    return Promise.resolve(new Response("{}", { status: 200 }));
  });
  const session = { get: async () => ({ token: "t" }) } as unknown as Session;
  const api = new WidgetApi("wk_test", session);
  await expect(api.request("/conversations")).resolves.toBeInstanceOf(Response);
  expect(seen).toHaveLength(1);
});
