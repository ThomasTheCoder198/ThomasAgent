import { afterEach, describe, expect, it, vi } from "vitest";
import { bootFrame } from "../src/frame/ui/boot";

const url = (input: RequestInfo | URL) => (typeof input === "string" ? input : String(input));

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
  document.body.innerHTML = "";
  document.head.innerHTML = "";
});

describe("frame boot", () => {
  it("starts blank: no conversations request, and the session carries a pageSessionId", async () => {
    document.head.innerHTML =
      '<meta name="thomas-widget" content=\'{"key":"wk_test","parentOrigin":"https://parent.example"}\'>';
    document.body.innerHTML = '<div id="app"></div>';
    const calls: { path: string; body: string }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const path = url(input);
        calls.push({ path, body: String(init?.body ?? "") });
        const data = path.endsWith("/config")
          ? {
              agentName: "Agent",
              greeting: "Hi",
              accentColor: null,
              locale: "en",
              identityForm: "off",
              citationVisibility: "snippet",
            }
          : {
              visitorId: "vis_1",
              credential: "secret",
              token: "token",
              expiresAt: new Date(Date.now() + 900000).toISOString(),
              requiresIdentity: false,
            };
        return Promise.resolve(new Response(JSON.stringify({ data })));
      }),
    );
    await bootFrame(document);
    expect(calls.some((call) => call.path.includes("/conversations"))).toBe(false);
    const session = calls.find((call) => call.path.endsWith("/sessions"));
    expect(JSON.parse(session?.body ?? "{}")).toHaveProperty("pageSessionId");
  });
});
