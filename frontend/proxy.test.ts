import { NextRequest } from "next/server";
import { unstable_doesMiddlewareMatch } from "next/experimental/testing/server";
import { describe, expect, it } from "vitest";

import { SESSION_COOKIE } from "@/features/auth/paths";
import { CURRENT_ORG_COOKIE } from "@/features/orgs/contract";

import { config, proxy } from "./proxy";

describe("proxy", () => {
  it.each(["?email=a%40b.c&password=x", "?password=x", "?email=a%40b.c&next=%2Fchat", "?password="])(
    "strips credential query %s before rendering login",
    (query) => {
      const response = proxy(new NextRequest(`http://localhost/login${query}`));
      expect(response.status).toBe(303);
      expect(response.headers.get("location")).toBe("http://localhost/login");
      expect(response.headers.get("cache-control")).toBe("no-store");
      expect(response.headers.get("referrer-policy")).toBe("no-referrer");
    },
  );
  it("discards a native POST without reading or storing credentials", () => {
    const request = new NextRequest("http://localhost/login?next=%2Fchat", {
      method: "POST",
      body: "email=synthetic%40example.test&password=synthetic",
    });
    const response = proxy(request);
    expect(response.status).toBe(303);
    expect(response.headers.get("location")).toBe("http://localhost/login");
    expect(response.cookies.getAll()).toEqual([]);
    expect(request.bodyUsed).toBe(false);
  });
  it("lets a server action on login through, so the language menu works", () => {
    const request = new NextRequest("http://localhost/login", {
      method: "POST",
      headers: { "next-action": "synthetic-action-id" },
    });
    expect(proxy(request).headers.get("x-middleware-next")).toBe("1");
  });
  it("allows clean login and safe next queries without authentication", () => {
    expect(config.matcher).toContain("/login");
    const response = proxy(new NextRequest("http://localhost/login?next=%2Fchat"));
    expect(response.headers.get("x-middleware-next")).toBe("1");
    expect(response.headers.get("location")).toBeNull();
  });
  it("remembers the org a page under /orgs/{id} shows", () => {
    const request = new NextRequest("http://localhost/orgs/3f2b/knowledge-bases", {
      headers: { cookie: `${SESSION_COOKIE}=s` },
    });
    expect(proxy(request).cookies.get(CURRENT_ORG_COOKIE)?.value).toBe("3f2b");
  });
  it("leaves the cookie alone elsewhere", () => {
    const request = new NextRequest("http://localhost/agents", {
      headers: { cookie: `${SESSION_COOKIE}=s` },
    });
    expect(proxy(request).cookies.get(CURRENT_ORG_COOKIE)).toBeUndefined();
  });
});

describe("proxy matcher and the installable app", () => {
  const matches = (url: string) => unstable_doesMiddlewareMatch({ config, url });

  it.each([
    "/manifest.webmanifest",
    "/serwist/sw.js",
    "/icon.png",
    "/apple-icon.png",
    "/icons/icon-192.png",
    "/icons/maskable-512.png",
    "/offline",
  ])("lets a logged-out browser fetch %s without a login redirect", (url) => {
    expect(matches(url)).toBe(false);
  });

  it.each([
    "/api/v1/auth/login",
    "/api/v1/auth/providers",
    "/api/v1/auth/google/start",
    "/api/v1/auth/google/callback?state=s&code=c",
  ])("lets a logged-out browser reach the public auth route %s", (url) => {
    expect(matches(url)).toBe(false);
  });

  it.each([
    "/",
    "/chat",
    "/chat/3f2b",
    "/settings",
    "/orgs/3f2b/knowledge-bases",
    "/offline-report",
    "/iconic",
  ])("still guards %s", (url) => {
    expect(matches(url)).toBe(true);
  });
});
