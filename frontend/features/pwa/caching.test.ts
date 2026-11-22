// @vitest-environment node
import { describe, expect, it } from "vitest";
import { CacheFirst, NetworkOnly, type RuntimeCaching } from "serwist";

import { OFFLINE_ROUTE, offlineFallback, runtimeCaching } from "./caching";

const ORIGIN = "https://app.example.test";

type Shape = { mode?: RequestMode; destination?: RequestDestination; headers?: Record<string, string> };

/** What Serwist hands a route matcher; only the fields our matchers read. */
function context(href: string, { mode = "cors", destination = "", headers = {} }: Shape = {}) {
  const url = new URL(href, ORIGIN);
  const request = { url: url.href, mode, destination, headers: new Headers(headers) } as unknown as Request;
  return { url, request, sameOrigin: url.origin === ORIGIN, event: {} as ExtendableEvent };
}

/** The first rule that claims the request, as Serwist's router picks it; undefined = the browser fetches natively. */
function ruleFor(rules: RuntimeCaching[], href: string, shape?: Shape) {
  const ctx = context(href, shape);
  return rules.find((rule) => typeof rule.matcher === "function" && rule.matcher(ctx));
}

const navigate: Shape = { mode: "navigate", destination: "document" };

describe("service worker runtime caching", () => {
  const rules = runtimeCaching();

  it.each([
    ["chat stream", "/api/v1/orgs/x/chat", { headers: { accept: "text/event-stream" } }],
    ["API read", "/api/v1/orgs/x/conversations", {}],
    ["API navigation (OAuth callback)", "/api/v1/google/oauth/callback?code=1", navigate],
    ["RSC payload", "/chat/123?_rsc=abc", { headers: { RSC: "1" } }],
    ["presigned storage POST", "https://minio.example.test/kb-raw/x", {}],
    ["manifest", "/manifest.webmanifest", {}],
  ])("never intercepts the %s, so nothing authenticated is cached", (_label, href, shape) => {
    expect(ruleFor(rules, href, shape)).toBeUndefined();
  });

  it("serves built static assets cache-first", () => {
    const rule = ruleFor(rules, "/_next/static/chunks/app-1a2b.js");
    expect(rule?.handler).toBeInstanceOf(CacheFirst);
  });

  it("fetches a page navigation from the network only, so a stale chat page is never shown", () => {
    const rule = ruleFor(rules, "/chat/123", navigate);
    expect(rule?.handler).toBeInstanceOf(NetworkOnly);
  });

  it("falls back to the offline page for a document that cannot be fetched", () => {
    expect(OFFLINE_ROUTE).toBe("/offline");
    expect(offlineFallback.url).toBe(OFFLINE_ROUTE);
    expect(offlineFallback.matcher(context("/chat/123", navigate))).toBe(true);
    expect(offlineFallback.matcher(context("/_next/static/x.js", { destination: "script" }))).toBe(false);
  });
});
